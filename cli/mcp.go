package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/facet-framework/core/internal/safepath"
	"github.com/facet-framework/core/registry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// @facet: navigation/interfaces/mcp-server
// @facet-role: primary
func newMCPCmd(version string) *cobra.Command {
	// The server starts under an unmet pin and answers every tool call with
	// it instead (corePinMCPMiddleware), so the agent sees why, not "failed".
	return markPinExempt(&cobra.Command{
		Use:   "mcp",
		Short: "Serve the registry over MCP on stdio",
		Long: `Exposes the FACET registry to an agent as MCP tools and resources.

Tools: feature_find, feature_get, read_facet, anchor_resolve, anchor_list, rag_query,
registry_validate, source_view_get, and scenario_upsert and verification_add,
which change one existing record after validating the result. Installed products add tools under their own
namespace (<product>__<tool>). rag_query needs an index from 'facet rag index'.
Every feature record is also exposed as a readable resource.` + mcpToolsetHelp(),
		RunE: func(cmd *cobra.Command, args []string) error {
			server, stop := newMCPServerWithPlugins(registrySetForCommand(cmd), PluginsDir(), version)
			defer stop()
			server.AddReceivingMiddleware(corePinMCPMiddleware(ResolveRoot(cmd), version))

			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return server.Run(ctx, &mcp.StdioTransport{})
		},
	}, pinExemptReports)
}

type findInput struct {
	Query   string   `json:"query" jsonschema:"words to search for, in any order and case; each is matched in id, record and scenario labels, intent, scenario ids and statements, example cells, knowledge answers, test ids and anchor paths. Prefix with registry: to search one registry"`
	Mode    string   `json:"mode,omitempty" jsonschema:"lexical (default), by_owner, by_lifecycle, or by_anchor_path"`
	Limit   int      `json:"limit,omitempty" jsonschema:"maximum results, default 10 for a word search and 25 for a filter mode or an empty query"`
	Include []string `json:"include,omitempty" jsonschema:"record extension suffixes to add to the main record, for example [\"knowledge\"]; omit for the main record alone. There is no wildcard, and a suffix the project does not declare in .facetrc.yaml is an error"`
}

type findResult struct {
	Headline string `json:"headline"`
	ID       string `json:"id"`
	// Hits name where a lexical query matched: the field, the scenario,
	// knowledge slot, test or path it matched in, and a short snippet.
	Hits []findHit `json:"hits,omitempty"`
}

type findOutput struct {
	Matches []findResult `json:"matches"`
	Total   int          `json:"total"`
}

type getInput struct {
	ID      string   `json:"id" jsonschema:"exact feature id, three segments: domain/capability/feature. Ids are global across a monorepo's registries: the bare form returns every registry's record for that feature, and a registry:domain/capability/feature prefix narrows it to one"`
	Facets  []string `json:"facets,omitempty" jsonschema:"return the full record limited to these top-level facets"`
	Full    bool     `json:"full,omitempty" jsonschema:"return the whole parsed record instead of the compact view"`
	Include []string `json:"include,omitempty" jsonschema:"record extension suffixes to add to the main record, for example [\"knowledge\"]; omit for the main record alone. There is no wildcard, and a suffix the project does not declare in .facetrc.yaml is an error"`
}

// recordView is one registry's answer for a feature id. The compact view
// fills Summary, Scenarios, Verification, DecisionRecords and Sections; the
// full view fills Record instead.
type recordView struct {
	Registry        string             `json:"registry,omitempty"`
	Path            string             `json:"path"`
	SchemaVersion   string             `json:"schema_version"`
	Lifecycle       string             `json:"lifecycle"`
	Label           string             `json:"label,omitempty"`
	Summary         string             `json:"summary,omitempty"`
	Scenarios       []scenarioLine     `json:"scenarios,omitzero"`
	Verification    []verificationLine `json:"verification,omitzero"`
	DecisionRecords []string           `json:"decision_records,omitempty"`
	Sections        []readFacetSection `json:"sections,omitzero"`
	// Extensions lists every extension file the record has, included or not.
	Extensions    []extensionLine `json:"extensions,omitempty"`
	Record        map[string]any  `json:"record,omitzero"`
	KnowledgeGaps []string        `json:"knowledge_gaps,omitempty"`
	// Tickets lists the tracker issues the record names, each resolved
	// against the project's 'trackers:' so an agent can follow it to the why
	// a specification does not carry (FACET §3.7.1). Unresolved keys keep
	// their key and get no invented link.
	Tickets []ticketView `json:"tickets,omitempty"`
}

// ticketView is one ticket as an agent receives it: which field named it,
// for which scenario, in which relation, and where it lives.
type ticketView struct {
	Key       string `json:"key"`
	Source    string `json:"source"`
	Scenario  string `json:"scenario,omitempty"`
	Relation  string `json:"relation"`
	Tracker   string `json:"tracker,omitempty"`
	URL       string `json:"url,omitempty"`
	ByDefault bool   `json:"by_default,omitempty"`
}

// recordTickets collects the tickets a record names on lineage and on its
// scenarios. Read from the full record, so a caller narrowing the facets
// still gets them.
func recordTickets(fields map[string]any, trackers []facet.Tracker) []ticketView {
	var out []ticketView
	add := func(raw any, source, scenario string) {
		list, _ := raw.([]any)
		for _, item := range list {
			key, relation, named := "", "relates", ""
			switch v := item.(type) {
			case string:
				key = v
			case map[string]any:
				key, _ = v["key"].(string)
				if r, ok := v["relation"].(string); ok && r != "" {
					relation = r
				}
				named, _ = v["tracker"].(string)
			}
			if key == "" {
				continue
			}
			r := facet.ResolveTicket(trackers, key, named)
			out = append(out, ticketView{Key: key, Source: source, Scenario: scenario, Relation: relation,
				Tracker: r.Tracker, URL: r.URL, ByDefault: r.ByDefault})
		}
	}
	if lineage, ok := fields["lineage"].(map[string]any); ok {
		add(lineage["tickets"], "lineage.tickets", "")
	}
	if contract, ok := fields["contract"].(map[string]any); ok {
		scenarios, _ := contract["scenarios"].([]any)
		for _, raw := range scenarios {
			sc, _ := raw.(map[string]any)
			id, _ := sc["id"].(string)
			add(sc["tickets"], "contract.scenarios.tickets", id)
		}
	}
	return out
}

// scenarioLine is a contract scenario in the compact view: its id and the
// first line of its statement.
type scenarioLine struct {
	ID        string `json:"id"`
	Label     string `json:"label,omitempty"`
	Statement string `json:"statement,omitempty"`
}

// verificationLine is one verification entry in the compact view.
type verificationLine struct {
	Kind   string   `json:"kind"`
	ID     string   `json:"id"`
	Proves []string `json:"proves,omitempty"`
}

// getOutput always carries a list, even for the single record a project with
// one registry can ever return.
type getOutput struct {
	ID      string       `json:"id"`
	Records []recordView `json:"records"`
}

type readFacetInput struct {
	ID       string   `json:"id" jsonschema:"exact feature id, optionally prefixed with its registry as registry:domain/capability/feature"`
	Sections []string `json:"sections,omitempty" jsonschema:"section names to read, e.g. contract, verification, knowledge or a child such as contract.scenarios; a name found in the main record is read from there, otherwise from an included extension; prefix a name with suffix: (knowledge:knowledge) to read it from that extension; omit to list the sections with their sizes"`
	Include  []string `json:"include,omitempty" jsonschema:"record extension suffixes to add to the main record, for example [\"knowledge\"]; omit for the main record alone. There is no wildcard, and a suffix the project does not declare in .facetrc.yaml is an error"`
}

type readFacetSection struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
	Lines int    `json:"lines"`
	// File names the extension file the section is in; empty for the main
	// record.
	File string `json:"file,omitempty"`
}

// extensionLine is one extension file a record has, listed in the compact
// view so an agent knows what include would add.
type extensionLine struct {
	Suffix string `json:"suffix"`
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
}

type readFacetOutput struct {
	ID       string             `json:"id"`
	Path     string             `json:"path"`
	Bytes    int                `json:"bytes"`
	Sections []readFacetSection `json:"sections"`
	Text     string             `json:"text,omitempty"`
}

type resolveInput struct {
	Path string `json:"path" jsonschema:"repository-relative path to a source file"`
}

type resolveOutput struct {
	Features []string `json:"features"`
}

type anchorListInput struct {
	ID string `json:"id" jsonschema:"exact feature id, optionally prefixed with its registry as registry:domain/capability/feature"`
}

type anchorRef struct {
	Registry string `json:"registry,omitempty"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Role     string `json:"role,omitempty"`
}

// surfaceRef is a data-facet-ref attribute naming the feature: an anchor of
// kind surface, listed apart because it says where the feature is shown, not
// where it is built.
type surfaceRef struct {
	Registry  string   `json:"registry,omitempty"`
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	Scenarios []string `json:"scenarios"`
}

type anchorListOutput struct {
	Anchors  []anchorRef  `json:"anchors"`
	Surfaces []surfaceRef `json:"surfaces"`
	// Notes name what the answer could not include, such as opaque surface
	// references whose private mapping was unreadable.
	Notes []string `json:"notes,omitempty"`
}

type validateInput struct{}

type validateOutput struct {
	Findings []facet.Finding `json:"findings"`
	Passed   bool            `json:"passed"`
}

func buildMCPServer(set facet.RegistrySet, versions ...string) *mcp.Server {
	version := "dev"
	if len(versions) > 0 && versions[0] != "" {
		version = versions[0]
	}
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "facet",
		Title:   "FACET registry",
		Version: version,
	}, nil)

	addSourceViewTool(server, set)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "feature_find",
		Description: "Search the feature registry by words, in any order. Each word is matched in ids, record and scenario labels, intent, scenario ids and statements, example cells, knowledge answers, test ids and anchor paths; records matching every word rank first, then by where the words matched (id and intent count most). Each result carries up to three hits naming the scenario, knowledge slot, test or path that matched with a snippet, so you know which section to read. Prefer it to rg over the records: one call ranks the whole registry and returns ids instead of YAML lines. Modes by_owner, by_lifecycle and by_anchor_path filter instead. Prefix the query with 'registry:' to search one registry of a monorepo. Searches main records only; include names record extensions (such as knowledge) whose content is searched too.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in findInput) (*mcp.CallToolResult, findOutput, error) {
		out, err := featureFind(set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "feature_get",
		Description: "Retrieve a feature by exact id. By default returns a compact view, a fraction of the file's size: intent summary, each scenario's id with the first line of its statement, the record's and each scenario's label when set, the tests with the scenarios they prove, decision records, and the size of every section. Read exact sections with read_facet; pass full: true for the whole parsed record, or facets for named top-level parts of it. Every view shows the main record only; the compact view lists the record's extensions (such as knowledge or media) with their sizes, and include: [\"knowledge\"] adds the named ones. Cheaper than cat on the record. Always returns a list of records: ids are global, so a feature documented independently by two registries of a monorepo returns one entry each, which is how you compare them. Prefix the id with 'registry:' for just one. Unknown ids are an error — use feature_find to discover them.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getInput) (*mcp.CallToolResult, getOutput, error) {
		out, err := featureGet(set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "read_facet",
		Description: "Read part of a large feature record instead of the whole file. Without sections it returns the list of sections with their sizes; with sections it returns exactly those, as the file holds them, comments included. Use it when a record is too large to read whole — the Read hook points here — and feature_get when you want parsed fields. Reads the main record; include: [\"knowledge\"] adds the sections of that extension file, each naming its file.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readFacetInput) (*mcp.CallToolResult, readFacetOutput, error) {
		out, err := readFacet(set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "anchor_resolve",
		Description: "Resolve a source file to the feature ids anchored in it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in resolveInput) (*mcp.CallToolResult, resolveOutput, error) {
		out, err := anchorResolve(ctx, set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "anchor_list",
		Description: "List every source anchor for one feature, with file, line, and role, and every data-facet-ref surface in markup that presents it, with file, line, and the scenarios it names.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in anchorListInput) (*mcp.CallToolResult, anchorListOutput, error) {
		out, err := anchorList(set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rag_query",
		Description: "Search the registry by meaning rather than by id. Returns the record facets and generated documentation closest to a natural-language question, each with the file it came from and a similarity score. Use it when the words in the question match no id and no path — a convention, a relationship between features, anything whose answer is in prose. Use feature_get when you already know the id. Requires an index built by 'facet rag index'. Returns text from main records and generated docs; include names record extensions (such as knowledge) whose text may be returned too.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ragQueryInput) (*mcp.CallToolResult, ragQueryOutput, error) {
		out, err := ragQuery(ctx, set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "registry_validate",
		Description: "Run the registry's integrity checks over the whole registry and return every finding, including those of records nobody touched. To check your own change at the end of a task, run 'facet lint --changed' instead: it reports only the findings of what changed since HEAD.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ validateInput) (*mcp.CallToolResult, validateOutput, error) {
		scan := facet.ScanOptionsFromEnv()
		scan.View = set.Primary().SourceView
		report, err := facet.LintAll(set.Primary().Root, facet.LintOptions{Scan: scan})
		if err != nil {
			return nil, validateOutput{}, err
		}
		return nil, validateOutput{Findings: report.Findings, Passed: !report.Failed()}, nil
	})

	addRecordEditTools(server, set)
	addRegisteredMCPTools(server, set)
	addGlossaryTools(server, set)
	addRecordResources(server, set)
	addStatuslineProvider(server, set)
	addProductMCPTools(server, set)
	return server
}

// addRecordResources exposes each record as an MCP resource, so a client can
// browse the registry rather than only query it through tools.
func addRecordResources(server *mcp.Server, set facet.RegistrySet) {
	for _, reg := range set {
		addRegistryResources(server, set, reg)
	}
}

func addRegistryResources(server *mcp.Server, set facet.RegistrySet, reg facet.Registry) {
	records, err := reg.LoadFeatures()
	if err != nil {
		return
	}
	for _, rec := range records {
		path := rec.Path
		headline := rec.ID
		if summary := firstLine(rec.Intent()); summary != "" {
			headline = summary
		}
		// The URI carries the registry so two registries holding the same id
		// are two resources rather than one silently shadowing the other.
		name := set.Qualify(reg, rec.ID)
		server.AddResource(&mcp.Resource{
			URI:         "facet://features/" + name,
			Name:        name,
			Description: headline,
			MIMEType:    "application/yaml",
		}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			data, err := readRecordString(reg, path)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      req.Params.URI,
					MIMEType: "application/yaml",
					Text:     data,
				}},
			}, nil
		})
	}
}

func featureFind(set facet.RegistrySet, in findInput) (findOutput, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = 25
	}
	// A query may name the registry it means; in a monorepo that is how a
	// caller asks "what does the admin app do" without wading through the rest.
	wanted, text := splitQueryRegistry(set, strings.TrimSpace(in.Query))
	q := strings.ToLower(text)

	// Any mode other than the three filters is lexical.
	lexical := in.Mode != "by_owner" && in.Mode != "by_lifecycle" && in.Mode != "by_anchor_path"
	tokens := queryTokens(text)
	if in.Limit <= 0 && lexical && len(tokens) > 0 {
		// Ranked results carry hits; ten of them already outweigh a
		// filter's twenty-five bare ids.
		limit = 10
	}

	out := findOutput{Matches: []findResult{}}
	var ranked []rankedMatch
	for _, reg := range set {
		if wanted != "" && reg.Name != wanted {
			continue
		}
		if err := reg.CheckInclude(in.Include); err != nil {
			return findOutput{}, err
		}
		records, err := reg.LoadFeatures()
		if err != nil {
			return findOutput{}, err
		}

		var anchorsByID map[string][]facet.Anchor
		if in.Mode == "by_anchor_path" || (lexical && len(tokens) > 0) {
			scan := facet.ScanOptionsFromEnv()
			if len(reg.Sources) > 0 || reg.SourceView != nil {
				scan = reg.ScanOptions()
			}
			anchors, err := facet.ScanAnchors(reg.Root, scan)
			switch {
			case err == nil:
				anchorsByID = facet.AnchorsByID(anchors)
			case in.Mode == "by_anchor_path":
				return findOutput{}, err
			}
			// A lexical search treats anchor paths as one more field: a
			// source tree that cannot be scanned leaves them out rather than
			// failing a search the records alone can answer.
		}

		for _, rec := range records {
			// Only the main record and the included extensions are searched.
			rec.Fields = rec.View(in.Include)
			result := findResult{
				ID:       set.Qualify(reg, rec.ID),
				Headline: fmt.Sprintf("[%s] %s", rec.Lifecycle, firstLine(rec.Intent())),
			}
			if lexical && len(tokens) > 0 {
				var paths []string
				for _, a := range anchorsByID[rec.ID] {
					if a.BelongsTo(reg.Name) {
						paths = append(paths, mcpAnchorPath(reg, a))
					}
				}
				matched, score, hits := recordScore(recordTexts(rec, paths), tokens)
				if score == 0 {
					continue
				}
				result.Hits = hits
				ranked = append(ranked, rankedMatch{result: result, matched: matched, score: score})
				continue
			}
			if !matchesQuery(reg, rec, q, in.Mode, anchorsByID) {
				continue
			}
			out.Total++
			if len(out.Matches) < limit {
				out.Matches = append(out.Matches, result)
			}
		}
	}
	if len(ranked) > 0 {
		rankMatches(ranked)
		out.Total = len(ranked)
		for _, m := range ranked[:min(limit, len(ranked))] {
			out.Matches = append(out.Matches, m.result)
		}
	}
	return out, nil
}

func matchesQuery(reg facet.Registry, rec facet.Record, q, mode string, anchors map[string][]facet.Anchor) bool {
	if q == "" {
		return true
	}
	switch mode {
	case "by_owner":
		return strings.Contains(strings.ToLower(ownerOf(rec)), q)
	case "by_lifecycle":
		return strings.EqualFold(rec.Lifecycle, q)
	case "by_anchor_path":
		for _, a := range anchors[rec.ID] {
			if strings.Contains(strings.ToLower(mcpAnchorPath(reg, a)), q) {
				return true
			}
		}
		return false
	default:
		return strings.Contains(strings.ToLower(rec.ID), q) ||
			strings.Contains(strings.ToLower(rec.Intent()), q)
	}
}

func ownerOf(rec facet.Record) string {
	lineage, ok := rec.Fields["lineage"].(map[string]any)
	if !ok {
		return ""
	}
	owner, ok := lineage["owner"].(map[string]any)
	if !ok {
		return ""
	}
	team, _ := owner["team"].(string)
	return team
}

func featureGet(set facet.RegistrySet, in getInput) (getOutput, error) {
	// §6.3: exact matching only. A near-miss is an error with a pointer to
	// feature_find, never a guess at what the caller meant.
	if !facet.ValidFeatureID(in.ID) {
		return getOutput{}, errNotFeatureID(in.ID)
	}
	owners := set.Owners(in.ID)
	_, id := facet.SplitID(in.ID)
	if len(owners) == 0 {
		expected := set.Primary()
		return getOutput{}, fmt.Errorf("unknown feature id %q: no record at %s — use feature_find to discover ids",
			in.ID, expected.Rel(expected.PathForID(id)))
	}

	out := getOutput{ID: id, Records: []recordView{}}
	// Trackers are project-wide; a configuration that cannot be read leaves
	// tickets unresolved rather than failing the read of the record.
	var trackers []facet.Tracker
	if cfg, err := facet.LoadConfig(set.Primary().Root); err == nil {
		trackers = cfg.Trackers()
	}
	for _, reg := range owners {
		if err := reg.CheckInclude(in.Include); err != nil {
			return getOutput{}, err
		}
	}
	for _, reg := range owners {
		rec, err := reg.LoadRecord(reg.PathForID(id), "features")
		if err != nil {
			return getOutput{}, err
		}
		// Everything below reads the main record plus the included
		// extensions only. A knowledge extension that is not included shows
		// up in Extensions, never with its slots or gaps.
		extensions := extensionLines(reg, rec)
		rec.Fields = rec.View(in.Include)
		fields := rec.Fields
		tickets := recordTickets(fields, trackers)
		gaps := rec.KnowledgeGaps()
		view := recordView{
			Registry:      reg.Name,
			Path:          reg.Rel(rec.Path),
			SchemaVersion: rec.SchemaVersion,
			Lifecycle:     rec.Lifecycle,
			KnowledgeGaps: gaps,
			Tickets:       tickets,
			Extensions:    extensions,
		}

		// A facet filter asks for parsed fields by name, so it reads the full
		// record, narrowed; without either the answer is the compact view.
		if !in.Full && len(in.Facets) == 0 {
			fillCompactView(&view, rec)
			addExtensionSections(&view, reg, rec, in.Include)
			out.Records = append(out.Records, view)
			continue
		}

		if fields == nil {
			fields = map[string]any{}
		}
		if len(in.Facets) > 0 {
			filtered := make(map[string]any, len(in.Facets))
			for _, f := range in.Facets {
				if v, ok := fields[f]; ok {
					filtered[f] = v
				}
			}
			fields = filtered
		}
		view.Record = fields
		out.Records = append(out.Records, view)
	}
	return out, nil
}

// fillCompactView summarises a record: what it is for, the scenarios it
// promises, which tests prove them, and how large each section is, so a
// caller can read just the section it needs with read_facet. The sizes come
// from the file as it is now; when it cannot be read again, for instance
// because it was removed since it was parsed, the view leaves the sections
// out and keeps everything the parsed record already answers.
func fillCompactView(view *recordView, rec facet.Record) {
	view.Summary = strings.TrimSpace(rec.Intent())
	view.Label = rec.Label()
	view.Scenarios = []scenarioLine{}
	if contract, ok := rec.Fields["contract"].(map[string]any); ok {
		scenarios, _ := contract["scenarios"].([]any)
		for _, raw := range scenarios {
			sc, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, _ := sc["id"].(string)
			label, _ := sc["label"].(string)
			statement, _ := sc["statement"].(string)
			view.Scenarios = append(view.Scenarios, scenarioLine{ID: id, Label: label, Statement: firstLine(statement)})
		}
	}
	view.Verification = []verificationLine{}
	if verification, ok := rec.Fields["verification"].(map[string]any); ok {
		for _, kind := range sortedKeys(verification) {
			entries, _ := verification[kind].([]any)
			for _, raw := range entries {
				entry, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				line := verificationLine{Kind: kind}
				line.ID, _ = entry["id"].(string)
				proves, _ := entry["proves"].([]any)
				for _, p := range proves {
					if s, ok := p.(string); ok {
						line.Proves = append(line.Proves, s)
					}
				}
				view.Verification = append(view.Verification, line)
			}
		}
	}
	if intent, ok := rec.Fields["intent"].(map[string]any); ok {
		refs, _ := intent["decision_records"].([]any)
		for _, r := range refs {
			if s, ok := r.(string); ok {
				view.DecisionRecords = append(view.DecisionRecords, s)
			}
		}
	}
	raw, err := readFileString(rec.Path)
	if err != nil {
		return
	}
	view.Sections = []readFacetSection{}
	for _, sec := range facet.SectionOutline(raw) {
		view.Sections = append(view.Sections, readFacetSection{Name: sec.Name, Bytes: sec.Bytes, Lines: sec.Lines})
	}
}

// extensionLines lists a record's extension files with their sizes.
func extensionLines(reg facet.Registry, rec facet.Record) []extensionLine {
	var out []extensionLine
	for _, ext := range rec.Extensions {
		line := extensionLine{Suffix: ext.Suffix, Path: reg.Rel(ext.Path)}
		if info, err := os.Stat(ext.Path); err == nil {
			line.Bytes = int(info.Size())
		}
		out = append(out, line)
	}
	return out
}

// addExtensionSections adds the sections of every included extension file to
// the compact view, each naming its file.
func addExtensionSections(view *recordView, reg facet.Registry, rec facet.Record, include []string) {
	for _, suffix := range include {
		ext, ok := rec.Extension(suffix)
		if !ok {
			continue
		}
		raw, err := readRecordString(reg, ext.Path)
		if err != nil {
			continue
		}
		for _, sec := range facet.SectionOutline(raw) {
			if sec.Name == "schema_version" || sec.Name == "extends" {
				continue
			}
			view.Sections = append(view.Sections, readFacetSection{Name: sec.Name, Bytes: sec.Bytes, Lines: sec.Lines, File: reg.Rel(ext.Path)})
		}
	}
}

func readFacet(set facet.RegistrySet, in readFacetInput) (readFacetOutput, error) {
	if !facet.ValidFeatureID(in.ID) {
		return readFacetOutput{}, errNotFeatureID(in.ID)
	}
	owners := set.Owners(in.ID)
	_, id := facet.SplitID(in.ID)
	if len(owners) == 0 {
		expected := set.Primary()
		return readFacetOutput{}, fmt.Errorf("unknown feature id %q: no record at %s — use feature_find to discover ids",
			in.ID, expected.Rel(expected.PathForID(id)))
	}
	// Ids are global, so a bare id held by two registries is ambiguous for a
	// tool that returns text; answering with the first would be a quiet guess.
	if len(owners) > 1 {
		return readFacetOutput{}, fmt.Errorf("%q exists in %d registries — prefix it with one, as registry:%s", in.ID, len(owners), id)
	}
	reg := owners[0]
	if err := reg.CheckInclude(in.Include); err != nil {
		return readFacetOutput{}, err
	}
	path := reg.PathForID(id)
	raw, err := readRecordString(reg, path)
	if err != nil {
		return readFacetOutput{}, err
	}
	out := readFacetOutput{ID: id, Path: reg.Rel(path), Bytes: len(raw), Sections: []readFacetSection{}}
	mainNames := map[string]bool{}
	for _, s := range facet.SectionOutline(raw) {
		out.Sections = append(out.Sections, readFacetSection{Name: s.Name, Bytes: s.Bytes, Lines: s.Lines})
		mainNames[s.Name] = true
	}
	// Included extension files, read verbatim like the main record.
	type extFile struct {
		suffix, rel, raw string
		names            map[string]bool
	}
	var exts []extFile
	for _, suffix := range in.Include {
		extPath := facet.ExtensionPath(path, suffix)
		extRaw, err := readRecordString(reg, extPath)
		if err != nil {
			continue
		}
		f := extFile{suffix: suffix, rel: reg.Rel(extPath), raw: extRaw, names: map[string]bool{}}
		for _, s := range facet.SectionOutline(extRaw) {
			if s.Name == "schema_version" || s.Name == "extends" {
				continue
			}
			out.Sections = append(out.Sections, readFacetSection{Name: s.Name, Bytes: s.Bytes, Lines: s.Lines, File: f.rel})
			f.names[s.Name] = true
		}
		exts = append(exts, f)
	}
	var text strings.Builder
	for _, name := range in.Sections {
		suffix, bare, qualified := strings.Cut(name, ":")
		if !qualified {
			bare = name
		}
		if !qualified && (mainNames[bare] || len(exts) == 0) {
			part, err := facet.ReadSections(raw, []string{bare})
			if err != nil {
				return readFacetOutput{}, err
			}
			text.WriteString(part)
			continue
		}
		found := false
		for _, f := range exts {
			if (qualified && f.suffix != suffix) || !f.names[bare] {
				continue
			}
			part, err := facet.ReadSections(f.raw, []string{bare})
			if err != nil {
				return readFacetOutput{}, err
			}
			text.WriteString(strings.Replace(part, "# --- "+bare+" ---\n", "# --- "+bare+" ("+f.rel+") ---\n", 1))
			found = true
			break
		}
		if !found {
			if qualified && !slices.Contains(in.Include, suffix) {
				return readFacetOutput{}, fmt.Errorf("section %q names extension %q, which is not in include", name, suffix)
			}
			return readFacetOutput{}, fmt.Errorf("no section %q in %s or its included extensions", name, reg.Rel(path))
		}
	}
	out.Text = text.String()
	return out, nil
}

func anchorResolve(ctx context.Context, set facet.RegistrySet, in resolveInput) (resolveOutput, error) {
	root := set.Primary().Root
	var anchors []facet.Anchor
	var err error
	if view := set.Primary().SourceView; view != nil {
		if err = view.Validate(); err != nil {
			return resolveOutput{}, err
		}
		src, relative, resolveErr := view.ResolveReference(in.Path)
		if resolveErr != nil {
			return resolveOutput{}, resolveErr
		}
		raw, readErr := src.Read(relative)
		if readErr != nil {
			return resolveOutput{}, readErr
		}
		anchors = facet.ScanContent(filepath.Join(src.Root, filepath.FromSlash(relative)), raw)
		if err = view.Validate(); err != nil {
			return resolveOutput{}, err
		}
	} else {
		anchors, err = facet.ScanFileBeneath(ctx, root, in.Path)
	}
	if err != nil {
		return resolveOutput{}, fmt.Errorf("cannot read %s: %w", in.Path, err)
	}
	seen := map[string]bool{}
	out := resolveOutput{Features: []string{}}
	for _, a := range anchors {
		// The id is reported as the caller must address it: a tag that names
		// its registry keeps the name, and an unqualified tag in a monorepo
		// gains the name of whichever registry turns out to own it.
		name := a.Qualified()
		if a.Registry == "" {
			if reg, id, ok := set.Resolve(a.ID); ok {
				name = set.Qualify(reg, id)
			}
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out.Features = append(out.Features, name)
	}
	sort.Strings(out.Features)
	return out, nil
}

func anchorList(set facet.RegistrySet, in anchorListInput) (anchorListOutput, error) {
	if !facet.ValidFeatureID(in.ID) {
		return anchorListOutput{}, errNotFeatureID(in.ID)
	}
	owners := set.Owners(in.ID)
	_, id := facet.SplitID(in.ID)
	if len(owners) == 0 {
		return anchorListOutput{}, fmt.Errorf("unknown feature id %q — use feature_find to discover ids", in.ID)
	}
	// One id documented by two registries has anchors in both, and which
	// registry each sits in is the answer to "where does this feature live over
	// there" — so they are labelled rather than merged.
	out := anchorListOutput{Anchors: []anchorRef{}, Surfaces: []surfaceRef{}}
	seen := map[string]bool{}
	for _, reg := range owners {
		scan := facet.ScanOptionsFromEnv()
		if len(reg.Sources) > 0 || reg.SourceView != nil {
			scan = reg.ScanOptions()
		}
		anchors, surfaces, _, err := facet.ScanWithSurfaces(reg.Root, scan)
		if err != nil {
			return anchorListOutput{}, err
		}
		var mapping facet.SurfaceMap
		loadedMapping := false
		for _, s := range surfaces {
			if s.Token != "" {
				if !loadedMapping {
					// An unreadable mapping leaves tokens unresolved, as in
					// the editor; the anchors and readable surfaces still answer.
					if mapping, err = reg.LoadSurfaceMap(); err != nil {
						out.Notes = append(out.Notes, fmt.Sprintf("cannot read private surface mapping %s: %v; opaque surface references left unresolved", reg.Rel(reg.SurfaceMapPath()), err))
					}
					loadedMapping = true
				}
				s = mapping.Resolve(s)
			}
			if s.ID != id || !s.BelongsTo(reg.Name) {
				continue
			}
			rel := reg.Rel(s.Path)
			if s.Reference != "" {
				rel = s.Reference
			}
			key := "surface\x00" + reg.Name + "\x00" + rel + "\x00" + fmt.Sprint(s.Line) + "\x00" + s.Raw
			if seen[key] {
				continue
			}
			seen[key] = true
			out.Surfaces = append(out.Surfaces, surfaceRef{
				Registry: reg.Name, Path: rel, Line: s.Line, Scenarios: s.Scenarios,
			})
		}
		for _, a := range facet.AnchorsByID(anchors)[id] {
			if !a.BelongsTo(reg.Name) {
				continue
			}
			rel := mcpAnchorPath(reg, a)
			key := reg.Name + "\x00" + rel + "\x00" + fmt.Sprint(a.Line)
			if seen[key] {
				continue
			}
			seen[key] = true
			out.Anchors = append(out.Anchors, anchorRef{
				Registry: reg.Name, Path: rel, Line: a.Line, Role: a.Role,
			})
		}
	}
	return out, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// readFileString reads a record file the registry already loaded: a regular
// file of at most facet.MaxRecordBytes.
func readFileString(path string) (string, error) {
	data, err := safepath.ReadRegular(path, facet.MaxRecordBytes)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// readRecordString reads a record or extension file of reg the way the
// registry reads it, confined to its records directory.
func readRecordString(reg facet.Registry, path string) (string, error) {
	data, err := reg.ReadRecordFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// errNotFeatureID answers a tool call whose id is not a feature id at all.
func errNotFeatureID(id string) error {
	return fmt.Errorf("%q is not a feature id: ids are domain/capability/feature in lowercase kebab-case, optionally prefixed with registry: — use feature_find to discover them", id)
}

func mcpAnchorPath(reg facet.Registry, a facet.Anchor) string {
	if a.Reference != "" {
		return a.Reference
	}
	return reg.Rel(a.Path)
}
