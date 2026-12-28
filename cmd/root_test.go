package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReagentOperandsRegistry(t *testing.T) {
	const chartYAML = "apiVersion: v2\nname: redis\nversion: 0.1.0\n"

	for name, tc := range map[string]struct{ annotations, want string }{
		"default":    {"", "oci://ghcr.io/helmetica-framework/redis"},
		"annotation": {"annotations:\n  bundle.helmetica.io/registry: oci://example.com/charts\n", "oci://example.com/charts/redis"},
		"no scheme":  {"annotations:\n  bundle.helmetica.io/registry: example.com/charts/\n", "oci://example.com/charts/redis"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile("Chart.yaml", []byte(chartYAML+tc.annotations), 0o600); err != nil {
				t.Fatal(err)
			}

			a, b, status := reagentOperands(func(string) (string, error) { return "1.2.3", nil })
			if a != tc.want+":1.2.3" || b != "." || status != "" {
				t.Errorf("operands = (%q, %q, %q), want (%q, \".\", \"\")", a, b, status, tc.want+":1.2.3")
			}

			_, _, status = reagentOperands(func(string) (string, error) { return "", errors.New("not found") })
			if !strings.Contains(status, "not found") || !strings.Contains(status, registryAnnotation) {
				t.Errorf("status = %q, want the lookup error and the annotation", status)
			}
		})
	}
}
