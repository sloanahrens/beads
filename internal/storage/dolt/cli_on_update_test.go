package dolt

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

const cliOnUpdateVacuousMessage = "runtime reported no on update columns; detection would be vacuous"

// cliOnUpdateViolations returns one message for every runtime ON UPDATE column
// whose CLI SHOW CREATE TABLE definition line lacks the clause, or the vacuous
// message when runtime reported no such columns.
func cliOnUpdateViolations(runtimeColumns map[string][]string, cliShowCreate map[string]string) []string {
	total := 0
	for _, columns := range runtimeColumns {
		total += len(columns)
	}
	if total == 0 {
		return []string{cliOnUpdateVacuousMessage}
	}
	var violations []string
	for _, table := range slices.Sorted(maps.Keys(runtimeColumns)) {
		for _, column := range slices.Sorted(slices.Values(runtimeColumns[table])) {
			line := ""
			for _, l := range strings.Split(cliShowCreate[table], "\n") {
				if strings.HasPrefix(strings.TrimSpace(l), "`"+column+"` ") {
					line = l
				}
			}
			if !strings.Contains(strings.ToUpper(line), "ON UPDATE CURRENT_TIMESTAMP") {
				violations = append(violations, fmt.Sprintf("CLI SHOW CREATE TABLE %s: column %s lacks ON UPDATE CURRENT_TIMESTAMP", table, column))
			}
		}
	}
	return violations
}

func TestCLIOnUpdateViolations(t *testing.T) {
	t.Parallel()
	const withClause = "CREATE TABLE `issues` (\n  `updated_at` datetime DEFAULT NULL ON UPDATE CURRENT_TIMESTAMP\n)"
	const withoutClause = "CREATE TABLE `issues` (\n  `updated_at` datetime DEFAULT NULL\n)"
	const missingColumn = "CREATE TABLE `issues` (\n  `id` int NOT NULL\n)"
	runtime := map[string][]string{"issues": {"updated_at"}}
	lacks := "CLI SHOW CREATE TABLE issues: column updated_at lacks ON UPDATE CURRENT_TIMESTAMP"
	tests := []struct {
		name    string
		runtime map[string][]string
		ddl     map[string]string
		want    string
	}{
		{"clause present", runtime, map[string]string{"issues": withClause}, ""},
		{"clause removed", runtime, map[string]string{"issues": withoutClause}, lacks},
		{"missing column line", runtime, map[string]string{"issues": missingColumn}, lacks},
		{"no columns is vacuous", map[string][]string{}, map[string]string{}, cliOnUpdateVacuousMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := strings.Join(cliOnUpdateViolations(tt.runtime, tt.ddl), "\n")
			if got != tt.want {
				t.Fatalf("cliOnUpdateViolations() = %q, want %q", got, tt.want)
			}
		})
	}
}
