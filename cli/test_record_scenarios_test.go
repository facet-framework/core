// @facet: registry/integrity/record-scenario-execution
// @facet-role: related
package cli

import (
	"strings"
	"testing"
)

// Reports each received feature, with step statuses chosen by the scenario's
// @case tag suffix, then exits with $EXIT.
const recordScenarioCLIRunner = `set -eu
printf '[' > report.json
separator=
for feature do
  printf '%s{"uri":"%s","elements":[' "$separator" "$feature" >> report.json
  separator=,
  awk '
    function emit() {
      if (tag == "" || tag ~ /missing$/) return
      printf "%s{\"type\":\"scenario\",\"line\":9000,\"tags\":[{\"name\":\"%s\"}],\"steps\":[%s]}", sep, tag, steps
      sep=","
    }
    /^[[:space:]]*@case:/ { emit(); tag=$1; steps=""; next }
    /^[[:space:]]*(Given|When|Then|And) / {
      status="passed"
      if (tag ~ /failure$/) status="failed"
      if (tag ~ /undefined$/) status="undefined"
      steps = steps (steps == "" ? "" : ",") sprintf("{\"line\":%d,\"result\":{\"status\":\"%s\"}}", NR, status)
    }
    END { emit() }
  ' "$feature" >> report.json
  printf ']}' >> report.json
done
printf ']\n' >> report.json
exit "${EXIT:-0}"
`

func recordScenarioCLIProject(t *testing.T, failOn string, ids ...string) specProject {
	t.Helper()
	root := t.TempDir()
	record := "id: shop/cart/run\nlifecycle: active\ncontract:\n  scenarios:\n"
	for _, id := range ids {
		record += "    - id: " + id + "\n      statement: |\n        Given a cart\n        Then " + id + " happens\n"
	}
	writeSpecFixture(t, root, "docs/facets/features/shop/cart/run.yaml", record)
	writeSpecFixture(t, root, "run.sh", recordScenarioCLIRunner)
	writeSpecFixture(t, root, ".facetrc.yaml", "runners:\n  cucumber:\n    command: 'EXIT=1 sh run.sh \"$@\"'\n    report: cucumber-json\n    report_file: report.json\n    scenarios: record\n"+failOn)
	return specProject{root: root}
}

// Named mutation: let the runner's exit decide alone, or drop the scenario
// lines and their summary from the text report.
func TestRecordScenarioTextReportAndConfiguredExit(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	p := recordScenarioCLIProject(t, "", "passing", "failure", "undefined", "missing")
	text := specExecutionCLI(t, p, 1)
	for _, line := range []string{
		"  exit explained by the scenario states of its report; fail_on decides\n",
		"failed shop/cart/run\n",
		"  passed passing (@case:passing, runner cucumber)\n",
		"  failed failure (@case:failure, runner cucumber)\n",
		"  unproven undefined (@case:undefined, runner cucumber)\n",
		"  not-run missing (@case:missing, runner cucumber)\n",
		"Scenarios: 1 passed, 1 failed, 1 unproven, 1 not-run, 0 unmeasured (4 total)\n",
	} {
		if !strings.Contains(text, line) {
			t.Fatalf("text report misses %q:\n%s", line, text)
		}
	}
	p = recordScenarioCLIProject(t, "", "passing", "undefined")
	specExecutionCLI(t, p, 0)
	p = recordScenarioCLIProject(t, "    fail_on: [failed, unproven]\n", "passing", "undefined")
	specExecutionCLI(t, p, 1)
}
