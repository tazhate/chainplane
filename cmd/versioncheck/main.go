/*
Copyright (c) 2026 tazhate <hate@tazhate.ru>
SPDX-License-Identifier: Apache-2.0

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
// versioncheck checks upstream registries for newer blockchain node images and
// optionally updates internal/adapters/versions_gen.go with the latest tags.
package main

import (
	"bytes"
	"cmp"
	"context"
	"flag"
	"fmt"
	"go/format"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/template"
	"time"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
	"github.com/tazhate/chainplane/internal/adapters"
	_ "github.com/tazhate/chainplane/internal/adapters" // register all adapters via init()
	"github.com/tazhate/chainplane/internal/registry"
)

func main() {
	var (
		update      = flag.Bool("update", false, "write updated versions to versions_gen.go and README.md")
		filterChain = flag.String("chain", "", "check only this chain (e.g. bitcoin)")
		concurrency = flag.Int("concurrency", 10, "parallel registry requests")
		timeout     = flag.Duration("timeout", 3*time.Minute, "per-chain timeout, incl. Docker Hub rate-limit waits")
		allowMajor  = flag.Bool("allow-major", false, "also apply major version bumps with --update")
		readmeOnly  = flag.Bool("readme", false,
			"only rewrite the README image tables from versions_gen.go, without registry checks")
	)
	flag.Parse()

	if *readmeOnly {
		if err := updateReadme(); err != nil {
			log.Fatalf("failed to update README.md: %v", err)
		}
		return
	}

	ctx := context.Background()

	results := checkVersions(ctx, *filterChain, *concurrency, *timeout)

	printReport(results)

	if *update {
		newer := filterNewer(results, *allowMajor)
		if len(newer) == 0 {
			fmt.Println("\nNothing to update.")
		} else {
			if err := applyUpdates(newer); err != nil {
				log.Fatalf("failed to update versions_gen.go: %v", err)
			}
			fmt.Printf("\nUpdated %d image(s) in versions_gen.go\n", len(newer))
		}
		if err := updateReadme(); err != nil {
			log.Fatalf("failed to update README.md: %v", err)
		}
	}

	// Errors and unmatched policies mean the report cannot be trusted for
	// those chains. Fail so a scheduled run does not look green while blind.
	if failed := countFailures(results); failed > 0 {
		fmt.Fprintf(os.Stderr, "\n%d chain(s) with ERROR or NO MATCH\n", failed)
		os.Exit(1)
	}
}

// versionResult holds the check result for one chain+client pair.
type versionResult struct {
	Chain      chainsv1alpha2.Chain
	Client     string // "" means chain default
	CurrentRef string // full image ref
	CurrentTag string // tag portion of CurrentRef
	LatestTag  string // latest from registry (empty on error or no match)
	IsNewer    bool
	// IsMajor marks a newer tag that bumps the major version (minor for 0.x).
	IsMajor bool
	// SameMajorTag is the newest tag that is newer than CurrentTag without a
	// major bump. Set only when IsMajor, so a held-back major still lets
	// patch/minor releases of the current line through.
	SameMajorTag string
	// NoMatch means the registry answered but no stable tag matched the policy.
	NoMatch bool
	Err     error
}

func checkVersions(
	ctx context.Context, filterChain string, concurrency int, timeout time.Duration,
) []versionResult {
	all := adapters.All()

	type workItem struct {
		chain  chainsv1alpha2.Chain
		client string
		policy adapters.ChainVersionPolicy
	}

	var items []workItem
	for chain, adapter := range all {
		vp, ok := adapter.(adapters.VersionProvider)
		if !ok {
			continue
		}
		if filterChain != "" && string(chain) != filterChain {
			continue
		}
		// An empty policy means the chain's images are frozen on purpose.
		if policy := vp.VersionPolicy(); policy.Repository != "" {
			items = append(items, workItem{chain: chain, policy: policy})
		}
		if cp, ok := adapter.(adapters.ClientVersionProvider); ok {
			for client, policy := range cp.ClientVersionPolicies() {
				items = append(items, workItem{chain: chain, client: client, policy: policy})
			}
		}
	}

	sem := make(chan struct{}, concurrency)
	cache := &tagCache{}
	var mu sync.Mutex
	var results []versionResult
	var wg sync.WaitGroup

	for _, item := range items {
		wg.Add(1)
		go func(it workItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			reqCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			res := versionResult{Chain: it.chain, Client: it.client}

			currentRef := adapters.DefaultImageFor(it.chain, it.client)
			res.CurrentRef = currentRef
			res.CurrentTag = parseTag(currentRef)

			tags, err := cache.latestTags(reqCtx, it.policy)
			if err != nil {
				res.Err = err
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				return
			}

			pick, err := pickLatest(it.policy, res.CurrentTag, tags)
			res.LatestTag, res.IsNewer, res.IsMajor, res.SameMajorTag = pick.latest, pick.newer, pick.major, pick.sameMajor
			res.Err = err
			res.NoMatch = err == nil && res.LatestTag == ""

			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(item)
	}

	wg.Wait()
	slices.SortFunc(results, func(a, b versionResult) int {
		return cmp.Or(cmp.Compare(a.Chain, b.Chain), cmp.Compare(a.Client, b.Client))
	})
	return results
}

// tagCache fetches the tags of each registry repository and tag pattern once
// per run. OP Stack chains share the op-reth and op-node repositories, whose
// Artifact Registry tag lists are tens of MB each.
type tagCache struct {
	mu      sync.Mutex
	entries map[adapters.ChainVersionPolicy]*tagFetch
}

type tagFetch struct {
	once sync.Once
	tags []registry.TagEntry
	err  error
}

func (c *tagCache) latestTags(ctx context.Context, policy adapters.ChainVersionPolicy) ([]registry.TagEntry, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[adapters.ChainVersionPolicy]*tagFetch{}
	}
	f, ok := c.entries[policy]
	if !ok {
		f = &tagFetch{}
		c.entries[policy] = f
	}
	c.mu.Unlock()

	f.once.Do(func() {
		client, err := registry.NewClient(policy.Registry)
		if err != nil {
			f.err = err
			return
		}
		f.tags, f.err = client.LatestTags(ctx, policy, 25)
	})
	return f.tags, f.err
}

// pick is the outcome of comparing registry tags with the pinned tag.
type pick struct {
	latest    string // newest stable tag, "" if none matched
	newer     bool   // latest is newer than the pin
	major     bool   // latest is a major bump over the pin
	sameMajor string // newest non-major update when major, else ""
}

// pickLatest selects the newest stable tag for policy and compares it with
// currentTag. If TagPattern has a named group "version", stability and semver
// checks apply to that capture, so build-suffixed tags such as stellar's
// "29.0.0-3589.4eb833373.noble" can be tracked. An empty latest with a nil
// error means no tag matched.
func pickLatest(policy adapters.ChainVersionPolicy, currentTag string, tags []registry.TagEntry) (pick, error) {
	pattern, err := regexp.Compile(policy.TagPattern)
	if err != nil {
		return pick{}, fmt.Errorf("compile tag pattern %q: %w", policy.TagPattern, err)
	}
	group := pattern.SubexpIndex("version")
	versionOf := func(tag string) string {
		if group < 0 {
			return tag
		}
		if m := pattern.FindStringSubmatch(tag); m != nil {
			return m[group]
		}
		return ""
	}

	// Collect all stable tags, then pick the semver-max — registries
	// don't guarantee ordering (Docker Hub sorts by last_pushed, which
	// can rank a stale patch above a real major release).
	byVersion := make(map[string]string, len(tags))
	stable := make([]string, 0, len(tags))
	for _, t := range tags {
		v := versionOf(t.Tag)
		if v == "" || !isStableTag(v, policy.TagPrefix) {
			continue
		}
		byVersion[v] = t.Tag
		stable = append(stable, v)
	}
	latestVersion := registry.Newest(stable, policy.TagPrefix)
	if latestVersion == "" {
		return pick{}, nil
	}

	// A pin that predates the pattern (e.g. stellar's old "v19.12.0") is
	// compared as-is.
	currentVersion := cmp.Or(versionOf(currentTag), currentTag)
	p := pick{
		latest: byVersion[latestVersion],
		newer:  registry.IsNewer(latestVersion, currentVersion, policy.TagPrefix),
	}
	p.major = p.newer && registry.IsMajorBump(latestVersion, currentVersion, policy.TagPrefix)
	if p.major {
		sameLine := slices.DeleteFunc(slices.Clone(stable), func(v string) bool {
			return !registry.IsNewer(v, currentVersion, policy.TagPrefix) ||
				registry.IsMajorBump(v, currentVersion, policy.TagPrefix)
		})
		if v := registry.Newest(sameLine, policy.TagPrefix); v != "" {
			p.sameMajor = byVersion[v]
		}
	}
	return p, nil
}

// filterNewer returns the results to apply. Major bumps are held back unless
// allowMajor is set: they need a smoke run before becoming a default.
// A held major still applies SameMajorTag when there is one.
func filterNewer(results []versionResult, allowMajor bool) []versionResult {
	var out []versionResult
	for _, r := range results {
		switch {
		case !r.IsNewer:
		case !r.IsMajor || allowMajor:
			out = append(out, r)
		case r.SameMajorTag != "":
			r.LatestTag = r.SameMajorTag
			out = append(out, r)
		}
	}
	return out
}

func countFailures(results []versionResult) int {
	n := 0
	for _, r := range results {
		if r.Err != nil || r.NoMatch {
			n++
		}
	}
	return n
}

func resultStatus(r versionResult) string {
	switch {
	case r.Err != nil:
		return fmt.Sprintf("ERROR: %v", r.Err)
	case r.NoMatch:
		return "NO MATCH"
	case r.IsMajor && r.SameMajorTag != "":
		return "MAJOR AVAILABLE (same line: " + r.SameMajorTag + ")"
	case r.IsMajor:
		return "MAJOR AVAILABLE"
	case r.IsNewer:
		return "UPDATE AVAILABLE"
	default:
		return "up to date"
	}
}

func printReport(results []versionResult) {
	fmt.Printf("%-30s %-30s %-20s %s\n", "CHAIN", "CURRENT TAG", "LATEST TAG", "STATUS")
	fmt.Println(strings.Repeat("-", 100))
	for _, r := range results {
		name := string(r.Chain)
		if r.Client != "" {
			name += "/" + r.Client
		}
		fmt.Printf("%-30s %-30s %-20s %s\n", name, r.CurrentTag, r.LatestTag, resultStatus(r))
	}
}

// applyUpdates patches the chainDefaultImages entries and rewrites versions_gen.go.
func applyUpdates(updates []versionResult) error {
	genPath, err := versionsGenPath()
	if err != nil {
		return err
	}

	images, err := parseVersionsGen(genPath)
	if err != nil {
		return fmt.Errorf("parsing versions_gen.go: %w", err)
	}

	for _, u := range updates {
		clients, ok := images[u.Chain]
		if !ok {
			continue
		}
		if oldRef, ok2 := clients[u.Client]; ok2 {
			clients[u.Client] = replaceTag(oldRef, u.LatestTag)
		}
	}

	return writeVersionsGen(genPath, images)
}

// knownVersionPrefixes are network/release prefixes some projects prepend to an
// otherwise clean version (e.g. "mainnet-v1.8.0", "GreatVoyage-v4.8.1"). These
// must NOT cause a tag to be classified as unstable. They are stripped (in
// addition to the policy prefix) before the semver shape is validated.
var knownVersionPrefixes = []string{
	"mainnet-", "testnet-", "greatvoyage-", "scroll-", "plume-", "arrowhead-",
}

// stableTagRe matches a clean semver-ish version with no pre-release / build
// suffix: an optional leading "v", then dot-separated numeric components.
// Examples that match: v28.0, v1.101411.2, 1.37.2, 10.6.2.
// Anything carrying a "-<something>" (e.g. -rc.1, -synctest.0, -cdfpl.1,
// -overrides.1, -beta) or other non-numeric junk fails to match.
var stableTagRe = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+)*$`)

// isStableTag reports whether tag is a stable release — not a pre-release,
// nightly, service build, or floating tag. prefix (the policy TagPrefix, e.g.
// "GreatVoyage-" for TRON) is stripped before the check, as are any of the
// well-known network prefixes some op-stack / cosmos projects prepend.
//
// The check is structural rather than a brittle keyword denylist: after
// stripping recognized prefixes, the remaining tag must be a clean semver
// (optionally "v"-prefixed) with no "-<suffix>" component. This rejects
// op-stack service builds such as v1.101511.1-cdfpl.1, v1.101605.0-synctest.0,
// and v1.101308.2-overrides.1 without needing to enumerate every suffix.
func isStableTag(tag, prefix string) bool {
	stripped := strings.TrimPrefix(tag, prefix)
	lower := strings.ToLower(stripped)

	// Strip any single known network/release prefix that precedes the version.
	for _, p := range knownVersionPrefixes {
		if strings.HasPrefix(lower, p) {
			lower = strings.TrimPrefix(lower, p)
			break
		}
	}

	// Must be a clean, dotted numeric version with no pre-release/build suffix.
	return stableTagRe.MatchString(lower)
}

// parseTag extracts the tag from an image reference (everything after the last ":").
func parseTag(imageRef string) string {
	if i := strings.LastIndex(imageRef, ":"); i >= 0 {
		return imageRef[i+1:]
	}
	return imageRef
}

// replaceTag swaps the tag portion of an image reference.
func replaceTag(imageRef, newTag string) string {
	if i := strings.LastIndex(imageRef, ":"); i >= 0 {
		return imageRef[:i+1] + newTag
	}
	return imageRef + ":" + newTag
}

// versionsGenPath resolves the path to versions_gen.go by walking up to find go.mod.
func versionsGenPath() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "internal", "adapters", "versions_gen.go"), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("could not locate go.mod (run from repo root)")
}

// mapEntryRe matches Go map string entries in both normal and aligned formats:
//
//	"key": "value",
//	"key":    "value",
var mapEntryRe = regexp.MustCompile(`^"([^"]*)"\s*:\s*"([^"]*)"\s*,?\s*$`)

// parseVersionsGen reads versions_gen.go and extracts the chainDefaultImages map.
// Relies on the machine-generated file having a stable, well-known format.
func parseVersionsGen(path string) (map[chainsv1alpha2.Chain]map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	result := make(map[chainsv1alpha2.Chain]map[string]string)
	lines := strings.Split(string(data), "\n")

	var currentChain chainsv1alpha2.Chain
	inMap := false
	inChain := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if strings.Contains(trimmed, "chainDefaultImages") && strings.Contains(trimmed, "{") {
			inMap = true
			continue
		}
		if !inMap {
			continue
		}

		// Chain entry: chainsv1alpha2.ChainBitcoin: {
		if strings.HasPrefix(trimmed, "chainsv1alpha2.Chain") && strings.HasSuffix(trimmed, ": {") {
			constName := strings.TrimPrefix(strings.TrimSuffix(trimmed, ": {"), "chainsv1alpha2.")
			currentChain = lookupChainByConst(constName)
			result[currentChain] = make(map[string]string)
			inChain = true
			continue
		}

		if inChain {
			// Client entry: "key": "value",  or aligned: "key":   "value",
			if m := mapEntryRe.FindStringSubmatch(trimmed); m != nil {
				result[currentChain][m[1]] = m[2]
				continue
			}
			if trimmed == "}," || trimmed == "}" {
				inChain = false
				currentChain = ""
			}
		}

		if trimmed == "}" && !inChain {
			break
		}
	}

	return result, nil
}

// lookupChainByConst finds the Chain value for a given Go constant name like "ChainBitcoin".
// It builds the lookup map lazily from the adapter registry.
var (
	constToChain     map[string]chainsv1alpha2.Chain
	constToChainOnce sync.Once
)

func lookupChainByConst(constName string) chainsv1alpha2.Chain {
	constToChainOnce.Do(func() {
		constToChain = make(map[string]chainsv1alpha2.Chain)
		for chain := range adapters.All() {
			constToChain[chainValueToConstName(string(chain))] = chain
		}
	})
	if chain, ok := constToChain[constName]; ok {
		return chain
	}
	// Fallback: return the const name as-is (shouldn't happen for well-formed files)
	return chainsv1alpha2.Chain(constName)
}

// chainValueToConstName maps chain string values to their exact Go constant names.
// Generated from api/v1alpha2/chaininstance_types.go — update when new chains are added.
func chainValueToConstName(value string) string {
	return chainConstNames[value]
}

// chainConstNames is the authoritative map from chain runtime value to Go constant name.
var chainConstNames = map[string]string{
	"abstract":         "ChainAbstract",
	"aptos":            "ChainAptos",
	"arbitrum":         "ChainArbitrum",
	"aurora":           "ChainAurora",
	"avalanche":        "ChainAvalanche",
	"axelar":           "ChainAxelar",
	"base":             "ChainBase",
	"berachain":        "ChainBerachain",
	"bitcoin":          "ChainBitcoin",
	"bittorrent":       "ChainBitTorrent",
	"blast":            "ChainBlast",
	"bob":              "ChainBob",
	"boba-eth":         "ChainBobaEth",
	"bsc":              "ChainBSC",
	"cardano":          "ChainCardano",
	"celo":             "ChainCelo",
	"core":             "ChainCore",
	"cosmos":           "ChainCosmos",
	"cronos":           "ChainCronos",
	"cronos-zkevm":     "ChainCronosZkEVM",
	"dash":             "ChainDash",
	"dogecoin":         "ChainDogecoin",
	"doma":             "ChainDoma",
	"dymension":        "ChainDymension",
	"ethereum":         "ChainEthereum",
	"ethereum-archive": "ChainEthereumArchive",
	"ethereum-beacon":  "ChainEthereumBeacon",
	"ethereum-classic": "ChainEthereumClassic",
	"everclear":        "ChainEverclear",
	"evmos":            "ChainEvmos",
	"fantom":           "ChainFantom",
	"filecoin":         "ChainFilecoin",
	"fraxtal":          "ChainFraxtal",
	"fuse":             "ChainFuse",
	"gnosis":           "ChainGnosis",
	"gnosis-beacon":    "ChainGnosisBeacon",
	"goat":             "ChainGoat",
	"gravity-alpha":    "ChainGravityAlpha",
	"haqq":             "ChainHaqq",
	"harmony":          "ChainHarmony",
	"hashkey":          "ChainHashKey",
	"hemi":             "ChainHemi",
	"hyperliquid":      "ChainHyperliquid",
	"immutable-zkevm":  "ChainImmutableZkEVM",
	"ink":              "ChainInk",
	"katana":           "ChainKatana",
	"kava":             "ChainKava",
	"klaytn":           "ChainKlaytn",
	"kroma":            "ChainKroma",
	"kusama":           "ChainKusama",
	"lens":             "ChainLens",
	"linea":            "ChainLinea",
	"lisk":             "ChainLisk",
	"litecoin":         "ChainLitecoin",
	"manta-pacific":    "ChainMantaPacific",
	"mantle":           "ChainMantle",
	"megaeth":          "ChainMegaETH",
	"metis":            "ChainMetis",
	"mezo":             "ChainMezo",
	"moca":             "ChainMoca",
	"mode":             "ChainMode",
	"monad":            "ChainMonad",
	"moonbeam":         "ChainMoonbeam",
	"moonriver":        "ChainMoonriver",
	"morph":            "ChainMorph",
	"near":             "ChainNear",
	"opbnb":            "ChainOpBNB",
	"optimism":         "ChainOptimism",
	"osmosis":          "ChainOsmosis",
	"plasma":           "ChainPlasma",
	"playnance":        "ChainPlaynance",
	"plume":            "ChainPlume",
	"polkadot":         "ChainPolkadot",
	"polygon":          "ChainPolygon",
	"polygon-zkevm":    "ChainPolygonZkEVM",
	"ronin":            "ChainRonin",
	"rootstock":        "ChainRootstock",
	"scroll":           "ChainScroll",
	"sei":              "ChainSei",
	"shibarium":        "ChainShibarium",
	"solana":           "ChainSolana",
	"soneium":          "ChainSoneium",
	"sonic":            "ChainSonic",
	"starknet":         "ChainStarknet",
	"stellar":          "ChainStellar",
	"sui":              "ChainSui",
	"superseed":        "ChainSuperseed",
	"swell":            "ChainSwell",
	"taiko":            "ChainTaiko",
	"telos":            "ChainTelos",
	"thundercore":      "ChainThundercore",
	"ton":              "ChainTON",
	"tron":             "ChainTRON",
	"unichain":         "ChainUnichain",
	"viction":          "ChainViction",
	"wemix":            "ChainWemix",
	"worldchain":       "ChainWorldchain",
	"xrp":              "ChainXRP",
	"zero-network":     "ChainZeroNetwork",
	"zircuit":          "ChainZircuit",
	"zksync":           "ChainZkSync",
	"zora":             "ChainZora",
}

// versionsGenTemplate is the template for regenerating versions_gen.go.
const versionsGenTemplate = `// Code generated by cmd/versioncheck on {{.Date}}. DO NOT EDIT.

package adapters

import (
	"strings"

	chainsv1alpha2 "github.com/tazhate/chainplane/api/v1alpha2"
)

//go:generate go run ../../cmd/versioncheck --update

// chainDefaultImages maps each chain and optional client to its default container image.
// Inner key: lowercase client name, or "" for the chain default.
var chainDefaultImages = map[chainsv1alpha2.Chain]map[string]string{
{{- range .Entries}}
	chainsv1alpha2.{{.ConstName}}: {
	{{- range .Clients}}
		{{printf "%q" .Key}}: {{printf "%q" .Image}},
	{{- end}}
	},
{{- end}}
}

// DefaultImageFor returns the default container image for a chain and client.
// Falls back to the chain default (key "") when the client has no dedicated entry.
func DefaultImageFor(chain chainsv1alpha2.Chain, client string) string {
	clients, ok := chainDefaultImages[chain]
	if !ok {
		return ""
	}
	if img, ok := clients[strings.ToLower(client)]; ok {
		return img
	}
	return clients[""]
}
`

type clientEntry struct {
	Key   string
	Image string
}

type chainEntry struct {
	ConstName string
	Clients   []clientEntry
}

type templateData struct {
	Date    string
	Entries []chainEntry
}

func writeVersionsGen(path string, images map[chainsv1alpha2.Chain]map[string]string) error {
	chains := make([]chainsv1alpha2.Chain, 0, len(images))
	for chain := range images {
		chains = append(chains, chain)
	}
	sort.Slice(chains, func(i, j int) bool { return chains[i] < chains[j] })

	// Ensure lookup is populated
	lookupChainByConst("_init")

	reverseMap := make(map[chainsv1alpha2.Chain]string)
	for constName, chain := range constToChain {
		reverseMap[chain] = constName
	}

	entries := make([]chainEntry, 0, len(chains))
	for _, chain := range chains {
		constName, ok := reverseMap[chain]
		if !ok {
			constName = chainValueToConstName(string(chain))
		}

		clients := images[chain]
		keys := make([]string, 0, len(clients))
		for k := range clients {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i] == "" {
				return true
			}
			if keys[j] == "" {
				return false
			}
			return keys[i] < keys[j]
		})

		clientEntries := make([]clientEntry, 0, len(keys))
		for _, k := range keys {
			clientEntries = append(clientEntries, clientEntry{Key: k, Image: clients[k]})
		}
		entries = append(entries, chainEntry{ConstName: constName, Clients: clientEntries})
	}

	data := templateData{
		Date:    time.Now().UTC().Format("2006-01-02"),
		Entries: entries,
	}

	tmpl, err := template.New("versions").Parse(versionsGenTemplate)
	if err != nil {
		return fmt.Errorf("parsing template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("executing template: %w", err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		_ = os.WriteFile(path+".debug", buf.Bytes(), 0644)
		return fmt.Errorf("formatting generated code: %w (debug written to %s.debug)", err, path)
	}

	return os.WriteFile(path, formatted, 0644)
}
