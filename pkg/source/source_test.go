package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v4/pkg/chart/loader"
	chart "helm.sh/helm/v4/pkg/chart/v2"

	"github.com/helmetica-framework/cupel/pkg/revision"
)

// demoChartPath is the shared render fixture, reused so source renders the same
// manifest the render package tests assert on.
const demoChartPath = "../render/testdata/demo"

// fakePuller returns the demo chart for any ref and records the refs it was
// asked to pull, so tests can assert which ref a Source built.
type fakePuller struct {
	ch    *chart.Chart
	pulls []string
}

func newFakePuller(t *testing.T) *fakePuller {
	t.Helper()
	raw, err := loader.Load(demoChartPath)
	if err != nil {
		t.Fatalf("load demo chart: %v", err)
	}
	ch, ok := raw.(*chart.Chart)
	if !ok {
		t.Fatalf("loaded value is not *chart.Chart")
	}
	return &fakePuller{ch: ch}
}

func (p *fakePuller) Pull(ref string) (*chart.Chart, error) {
	p.pulls = append(p.pulls, ref)
	return p.ch, nil
}

func (p *fakePuller) lastPull() string {
	if len(p.pulls) == 0 {
		return ""
	}
	return p.pulls[len(p.pulls)-1]
}

func TestOCIRendersDefaultsLabelIsRef(t *testing.T) {
	p := newFakePuller(t)
	manifest, label, err := OCI("oci://repo/demo:1.0.0").Render(p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if p.lastPull() != "oci://repo/demo:1.0.0" {
		t.Errorf("pulled %q, want the raw ref", p.lastPull())
	}
	if label != "oci://repo/demo:1.0.0" {
		t.Errorf("label = %q, want the ref", label)
	}
	if !strings.Contains(manifest, "replicas: 2") { // chart default, no overlay
		t.Errorf("manifest missing default replicas:\n%s", manifest)
	}
}

func TestClaimAppliesOverlayLabelIsOCIVersion(t *testing.T) {
	p := newFakePuller(t)
	c := revision.Claim{
		OCI:     "oci://repo/demo",
		Version: "2.0.0",
		Values:  map[string]any{"replicas": 5},
	}
	manifest, label, err := Claim(c).Render(p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if p.lastPull() != "oci://repo/demo:2.0.0" {
		t.Errorf("pulled %q, want oci:version", p.lastPull())
	}
	if label != "oci://repo/demo:2.0.0" {
		t.Errorf("label = %q, want oci:version", label)
	}
	if !strings.Contains(manifest, "replicas: 5") {
		t.Errorf("claim overlay not applied:\n%s", manifest)
	}
}

func TestRevisionAppliesOverlayLabelIsName(t *testing.T) {
	p := newFakePuller(t)
	r := revision.Revision{
		Name:    "podinfo-r3",
		OCI:     "oci://repo/demo",
		Version: "3.0.0",
		Values:  map[string]any{"replicas": 7},
	}
	manifest, label, err := Revision(r).Render(p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if p.lastPull() != "oci://repo/demo:3.0.0" {
		t.Errorf("pulled %q, want oci:version", p.lastPull())
	}
	if label != "podinfo-r3" {
		t.Errorf("label = %q, want revision name", label)
	}
	if !strings.Contains(manifest, "replicas: 7") {
		t.Errorf("revision overlay not applied:\n%s", manifest)
	}
}

func TestParseOCIRefIsOCISource(t *testing.T) {
	p := newFakePuller(t)
	// nil resolver: an oci:// operand must never consult it.
	src, err := Parse("oci://repo/demo:1.0.0", nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	_, label, err := src.Render(p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if label != "oci://repo/demo:1.0.0" { // OCI label is the raw ref
		t.Errorf("label = %q, want the ref (OCI source)", label)
	}
}

func TestParseClaimOperandUsesResolver(t *testing.T) {
	resolve := func(operand string) (revision.Claim, error) {
		if operand != "podinfo/my-app" {
			t.Errorf("resolver got %q", operand)
		}
		return revision.Claim{OCI: "oci://repo/demo", Version: "4.0.0", Values: map[string]any{"replicas": 9}}, nil
	}

	src, err := Parse("podinfo/my-app", resolve)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	p := newFakePuller(t)
	manifest, label, err := src.Render(p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if label != "oci://repo/demo:4.0.0" {
		t.Errorf("label = %q, want oci:version (claim source)", label)
	}
	if !strings.Contains(manifest, "replicas: 9") {
		t.Errorf("claim values not applied:\n%s", manifest)
	}
}

func TestParseResolverErrorPropagates(t *testing.T) {
	resolve := func(string) (revision.Claim, error) {
		return revision.Claim{}, errBoomSource
	}
	if _, err := Parse("podinfo/nope", resolve); err == nil {
		t.Fatal("expected resolver error to propagate")
	}
}

var errBoomSource = boomErr("boom")

type boomErr string

func (e boomErr) Error() string { return string(e) }

func TestParseLocalPaths(t *testing.T) {
	for _, op := range []string{".", "./chart", "../chart", "/abs/chart"} {
		s, err := Parse(op, nil)
		if err != nil {
			t.Fatalf("Parse(%q): %v", op, err)
		}
		if _, ok := s.(localSource); !ok {
			t.Errorf("Parse(%q) = %T, want localSource", op, s)
		}
	}
}

func TestLocalRendersFromDisk(t *testing.T) {
	manifest, label, err := Local(demoChartPath).Render(nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(manifest, "kind: Deployment") {
		t.Errorf("manifest missing deployment:\n%s", manifest)
	}
	if !strings.HasSuffix(label, " (local)") {
		t.Errorf("label = %q, want a (local) suffix", label)
	}
}

func TestLocalRejectsUnbuiltDependencies(t *testing.T) {
	dir := t.TempDir()
	chartYAML := "apiVersion: v2\nname: x\nversion: 0.1.0\ndependencies:\n  - name: azoth\n    version: 0.0.7\n    repository: oci://ghcr.io/helmetica-framework\n"
	if err := os.WriteFile(filepath.Join(dir, "Chart.yaml"), []byte(chartYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Local(dir).Render(nil)
	if err == nil || !strings.Contains(err.Error(), "azoth") {
		t.Errorf("err = %v, want missing azoth", err)
	}
}

// TestLocalResolvesCelValues: reagent values.yaml defaults hold "cel:"
// expressions; they must be evaluated, not rendered (or schema-checked) as
// strings.
func TestLocalResolvesCelValues(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Chart.yaml":        "apiVersion: v2\nname: celdemo\nversion: 0.1.0\n",
		"values.yaml":       "service:\n  instances: 3\ncluster:\n  instances: \"cel: values.service.instances\"\n  ha: \"cel: values.service.instances > 1\"\n  owner: \"cel: claim.name\"\n",
		"templates/cm.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\ndata:\n  instances: {{ .Values.cluster.instances | quote }}\n  ha: {{ .Values.cluster.ha | quote }}\n  owner: {{ .Values.cluster.owner | quote }}\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	manifest, _, err := Local(dir).Render(nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, want := range []string{`instances: "3"`, `ha: "true"`, `owner: "cupel"`} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest missing %s:\n%s", want, manifest)
		}
	}
}
