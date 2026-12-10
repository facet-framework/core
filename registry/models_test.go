package facet

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProcessReferencesInSchema01(t *testing.T) {
	const process = `  processes:
    - id: discount-approval
      model: docs/bpmn/pricing.bpmn
      element: Task_ApproveDiscount
      states: Approves the discount.
      scenarios: [discount-cap-applied]
`
	for _, tc := range []struct {
		name, contract string
		invalid        bool
	}{
		{"omitted", validBusinessRules, false},
		{"valid with business rules", validBusinessRules + process, false},
		{"optional scenarios", strings.Replace(process, "      scenarios: [discount-cap-applied]\n", "", 1), false},
		{"missing states", strings.Replace(process, "      states: Approves the discount.\n", "", 1), true},
		{"empty element", strings.Replace(process, "Task_ApproveDiscount", "\"\"", 1), true},
		{"invalid id", strings.Replace(process, "discount-approval", "Discount_Approval", 1), true},
		{"invalid scenario id", strings.Replace(process, "discount-cap-applied", "Discount_Cap", 1), true},
		{"duplicate scenarios", strings.Replace(process, "discount-cap-applied", "discount-cap-applied, discount-cap-applied", 1), true},
		{"unknown field", process + "      kind: task\n", true},
		{"wrong extension", strings.Replace(process, "pricing.bpmn", "pricing.dmn", 1), true},
		{"absolute model path", strings.Replace(process, "docs/bpmn", "/docs/bpmn", 1), true},
		{"drive-prefixed path", strings.Replace(process, "docs/bpmn", "C:/docs/bpmn", 1), true},
		{"escaping model path", strings.Replace(process, "docs/bpmn", "docs/../../bpmn", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := ruleSchemaErrors(businessRulesProject(t, tc.contract))
			if !tc.invalid {
				if len(errors) != 0 {
					t.Fatalf("schema errors = %v, want none", errors)
				}
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, "contract/processes/") {
				t.Fatalf("schema errors = %v, want one process reference error", errors)
			}
		})
	}
}

func TestModelConfigLoadsDeclaredSections(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		dmn, bpmn    *ModelConfig
		dmnDir       string
		bpmnDir      string
	}{
		{"no config", "", nil, nil, "rules", "docs/bpmn"},
		{"legacy BPMN", "bpmn:\n  directory: process/models\n", nil,
			&ModelConfig{Directory: "process/models", MaintainedBy: "modeler"}, "rules", "process/models"},
		{"declared defaults", "dmn: {}\nbpmn: {}\n",
			&ModelConfig{Directory: "rules", MaintainedBy: "modeler"},
			&ModelConfig{Directory: "docs/bpmn", MaintainedBy: "modeler"}, "rules", "docs/bpmn"},
		{"explicit ownership", "dmn:\n  directory: decisions\n  maintained_by: registry\nbpmn:\n  maintained_by: modeler\n  tool: Modeler A\n  url: https://example.com/models\n",
			&ModelConfig{Directory: "decisions", MaintainedBy: "registry"},
			&ModelConfig{Directory: "docs/bpmn", MaintainedBy: "modeler", Tool: "Modeler A", URL: "https://example.com/models"}, "decisions", "docs/bpmn"},
		{"labelled directories inherit and override maintenance", "bpmn:\n  tool: Modeler A\n  url: https://example.com/models\n  directories:\n    - {label: Ordering, path: docs/bpmn/ordering}\n    - {label: Shipping, path: services/shipping, maintained_by: registry, tool: Modeler B}\n", nil,
			&ModelConfig{MaintainedBy: "modeler", Tool: "Modeler A", URL: "https://example.com/models", Directories: []ModelDirectory{
				{Label: "Ordering", Path: "docs/bpmn/ordering", MaintainedBy: "modeler", Tool: "Modeler A", URL: "https://example.com/models"},
				{Label: "Shipping", Path: "services/shipping", MaintainedBy: "registry", Tool: "Modeler B", URL: "https://example.com/models"},
			}}, "rules", "docs/bpmn/ordering"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := LoadConfig(project(t, tc.config))
			if err != nil {
				t.Fatal(err)
			}
			check := func(name string, got, want *ModelConfig) {
				t.Helper()
				if (got == nil) != (want == nil) || (got != nil && !reflect.DeepEqual(*got, *want)) {
					t.Errorf("%s config = %+v, want %+v", name, got, want)
				}
			}
			check("dmn", cfg.DMN, tc.dmn)
			check("bpmn", cfg.BPMN, tc.bpmn)
			if cfg.DMNDirectory() != tc.dmnDir || cfg.BPMNDirectory() != tc.bpmnDir {
				t.Errorf("model directories = %q, %q, want %q, %q", cfg.DMNDirectory(), cfg.BPMNDirectory(), tc.dmnDir, tc.bpmnDir)
			}
		})
	}
}

func TestModelConfigValidatesAgainstShippedSchema(t *testing.T) {
	root := project(t, "")
	copySchemas(t, root)
	compiled, err := compileSchema(filepath.Join(root, "docs/facets/schema/facetrc.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Cases about modeler maintenance apply to the model sections only.
	modelOnly := map[string]bool{
		"modeler metadata": true, "registry maintenance": true, "invalid maintainer": true,
		"insecure URL": true, "missing URL host": true, "invalid tool type": true,
		"labelled directories": true, "invalid entry maintainer": true, "invalid entry URL": true,
	}
	for _, section := range []string{"dmn", "bpmn", "adr"} {
		for _, tc := range []struct {
			name, setting, field string
		}{
			{"defaults", "{}", ""},
			{"directory only", "{directory: docs/models}", ""},
			{"modeler metadata", "{maintained_by: modeler, tool: Camunda Modeler, url: 'https://example.com/models'}", ""},
			{"registry maintenance", "{maintained_by: registry}", ""},
			{"invalid directory", "{directory: ../models}", "directory"},
			{"invalid maintainer", "{maintained_by: repository}", "maintained_by"},
			{"insecure URL", "{url: 'http://example.com/models'}", "url"},
			{"missing URL host", "{url: 'https:///models'}", "url"},
			{"invalid tool type", "{tool: 42}", ""},
			{"unknown field", "{team: models}", ""},
			{"labelled directories", "{directories: [{label: A, path: models/a}, {label: B, path: models/b, maintained_by: registry, tool: Other, url: 'https://example.com/b'}]}", ""},
			{"invalid both forms", "{directory: models, directories: [{label: A, path: models/a}]}", "directory"},
			{"invalid directory path", "{directories: [{label: A, path: ../a}]}", "directories[0].path"},
			{"invalid missing label", "{directories: [{path: models/a}]}", "directories[0].label"},
			{"duplicate label, refused on load only", "{directories: [{label: A, path: models/a}, {label: A, path: models/b}]}", "directories[1].label"},
			{"duplicate path, refused on load only", "{directories: [{label: A, path: models/a}, {label: B, path: models/a}]}", "directories[1].path"},
			{"invalid entry maintainer", "{directories: [{label: A, path: models/a, maintained_by: team}]}", "directories[0].maintained_by"},
			{"invalid entry URL", "{directories: [{label: A, path: models/a, url: 'http://example.com'}]}", "directories[0].url"},
			{"invalid empty list", "{directories: []}", ""},
			{"invalid label with surrounding space", "{directories: [{label: 'A ', path: models/a}]}", "directories[0].label"},
			{"plain labelled directories", "{directories: [{label: A, path: models/a}, {label: B, path: models/b}]}", ""},
		} {
			if section == "adr" && modelOnly[tc.name] {
				continue
			}
			t.Run(section+"/"+tc.name, func(t *testing.T) {
				path := ConfigPath(root)
				writeFile(t, path, "schema_version: '0.1'\n"+section+": "+tc.setting+"\n")
				// JSON Schema cannot require labels or paths to be unique across
				// list entries, so the schema accepts those lists and the loader refuses them.
				wantInvalid := (strings.HasPrefix(tc.name, "invalid") || tc.field != "" || tc.name == "unknown field") &&
					!strings.HasSuffix(tc.name, "refused on load only")
				if err := compiled.Validate(toJSONValue(loadYAMLFields(path))); (err != nil) != wantInvalid {
					t.Errorf("schema error = %v, want invalid = %v", err, wantInvalid)
				}
				if tc.field != "" {
					if _, err := LoadConfig(root); err == nil || !strings.Contains(err.Error(), section+"."+tc.field) {
						t.Errorf("load error = %v, want error naming %s.%s", err, section, tc.field)
					}
				}
			})
		}
	}
}
