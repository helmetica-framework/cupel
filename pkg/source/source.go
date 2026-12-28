// Package source turns a diff operand — an OCI chart ref or a cluster claim
// reference — into a renderable manifest, so any two sources diff through one
// code path.
package source

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/helmetica-framework/chrysopoeia/pkg/celvalues"
	"helm.sh/helm/v4/pkg/chart/loader"
	chart "helm.sh/helm/v4/pkg/chart/v2"

	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/render"
	"github.com/helmetica-framework/cupel/pkg/revision"
)

// Source renders to a Kubernetes manifest for one side of a diff.
type Source interface {
	// Render pulls (if needed) and renders this source, returning the manifest
	// and a short label for the column header.
	Render(puller oci.Puller) (manifest, label string, err error)
}

// chartSource is the shared implementation behind every constructor: pull ref,
// render with overlay (nil for defaults), report label. The three constructors
// differ only in which ref, overlay, and label they set.
type chartSource struct {
	ref     string
	overlay map[string]any
	label   string
	// meta is what the chart's "cel:" value expressions see as the claim;
	// nil means the overlay is already resolved (a revision).
	meta *celvalues.Claim
}

// renderMeta stands in for the claim when a chart renders without one: the
// same release name and namespace render.RenderWith uses. A fresh value each
// call, so no source can change another's.
func renderMeta() *celvalues.Claim {
	return &celvalues.Claim{Name: render.ReleaseName, Namespace: render.ReleaseNamespace}
}

// OCI renders an OCI chart ref with its defaults. Label is the ref.
func OCI(ref string) Source {
	return &chartSource{ref: ref, overlay: nil, label: ref, meta: renderMeta()}
}

// Claim renders a claim's chart with the claim's values overlaid. Label is
// "oci:version".
func Claim(c revision.Claim) Source {
	return claimAt(c.OCI+":"+c.Version, c)
}

// claimAt renders the chart at ref as claim c would get it: with the claim's
// values and identity. Label is the ref.
func claimAt(ref string, c revision.Claim) Source {
	overlay, meta := claimInputs(c)
	return &chartSource{ref: ref, overlay: overlay, label: ref, meta: meta}
}

// claimInputs returns what a chart renders with for claim c: the claim's
// values plus the __claim__ block the controller injects into its revisions,
// and the claim as the chart's "cel:" expressions see it.
func claimInputs(c revision.Claim) (map[string]any, *celvalues.Claim) {
	overlay := maps.Clone(c.Values)
	if overlay == nil {
		overlay = map[string]any{}
	}
	overlay["__claim__"] = map[string]any{
		"apiVersion": c.APIVersion,
		"kind":       c.Kind,
		"name":       c.Name,
		"namespace":  c.Namespace,
		"uid":        string(c.UID),
	}
	return overlay, &celvalues.Claim{Name: c.Name, Namespace: c.Namespace, Labels: c.Labels, Annotations: c.Annotations}
}

// Revision renders a revision's chart with the revision's values overlaid.
// Label is the revision name, so the revision TUI column header stays
// meaningful.
func Revision(r revision.Revision) Source {
	ref := r.OCI + ":" + r.Version
	return &chartSource{
		overlay: r.Values,
		label:   r.Name,
		ref:     ref,
	}
}

// ClaimResolver turns a <kind>/<name> claim operand into its Claim, typically
// by fetching the instance from the cluster.
type ClaimResolver func(operand string) (revision.Claim, error)

// isPath reports whether operand is a local chart directory: ".", "./…",
// "../…" or an absolute path.
//
// ponytail: prefix rule, not os.Stat, so "instance/my-app" never turns
// into a path just because a folder of that name happens to exist.
func isPath(operand string) bool {
	return operand == "." || strings.HasPrefix(operand, "./") || strings.HasPrefix(operand, "../") || filepath.IsAbs(operand)
}

// IsClaim reports whether operand is a <kind>/<name> claim reference.
func IsClaim(operand string) bool {
	return !strings.HasPrefix(operand, "oci://") && !isPath(operand) && strings.Contains(operand, "/")
}

// ParsePair turns the two weigh CLI operands into Sources. An operand is an
// "oci://" ref, a local chart directory (see isPath), a claim reference handed
// to resolve (resolver errors surface unwrapped, they already name the
// operand), or a bare version of the other operand's claim. Next to a claim,
// the other side renders with that claim's values, so the diff shows what the
// claim would get; without one, charts render with their defaults. resolve may
// be nil if no operand is a claim reference.
func ParsePair(a, b string, resolve ClaimResolver) (Source, Source, error) {
	var claimA, claimB *revision.Claim
	if IsClaim(a) {
		c, err := resolve(a)
		if err != nil {
			return nil, nil, err
		}
		claimA = &c
	}
	if IsClaim(b) {
		c, err := resolve(b)
		if err != nil {
			return nil, nil, err
		}
		claimB = &c
	}

	srcA, err := parse(a, claimA, claimB)
	if err != nil {
		return nil, nil, err
	}
	srcB, err := parse(b, claimB, claimA)
	if err != nil {
		return nil, nil, err
	}
	return srcA, srcB, nil
}

// parse builds the Source for one operand. own is the claim it names, other
// the claim on the opposite side; either may be nil.
func parse(operand string, own, other *revision.Claim) (Source, error) {
	switch {
	case own != nil:
		return Claim(*own), nil
	case isPath(operand):
		return localSource{dir: operand, claim: other}, nil
	case strings.HasPrefix(operand, "oci://"):
		if other == nil {
			return OCI(operand), nil
		}
		return claimAt(operand, *other), nil
	case other == nil:
		return nil, fmt.Errorf("%q is not an oci:// ref, a path or a <resource>[.<group>]/<name> claim; a bare version needs a claim as the other operand", operand)
	default:
		return claimAt(other.OCI+":"+operand, *other), nil
	}
}

// Render pulls the ref and renders it with the overlay; a nil overlay renders
// the chart defaults.
func (s *chartSource) Render(puller oci.Puller) (manifest, label string, err error) {
	chrt, err := puller.Pull(s.ref)
	if err != nil {
		return "", "", err
	}

	values, err := resolveCEL(chrt, s.overlay, s.meta)
	if err != nil {
		return "", "", err
	}

	manifest, err = render.RenderWith(chrt, values)
	if err != nil {
		return "", "", err
	}

	return manifest, s.label, nil
}

// resolveCEL evaluates the "cel:" expressions in the chart's values.yaml against
// overlay and meta with chrysopoeia's own evaluator, so the chart renders with
// the values the controller would give it. A nil meta returns overlay as is.
func resolveCEL(ch *chart.Chart, overlay map[string]any, meta *celvalues.Claim) (map[string]any, error) {
	if meta == nil {
		return overlay, nil
	}
	pre, err := celvalues.NewFromChart(ch)
	if err != nil {
		return nil, fmt.Errorf("compiling cel values: %w", err)
	}
	// The evaluator deep-copies values as JSON data, so plain Go numbers
	// (an int from a caller) must become JSON numbers first, the same shape
	// revision values have after their own JSON decode.
	raw, err := json.Marshal(overlay)
	if err != nil {
		return nil, fmt.Errorf("encoding values: %w", err)
	}
	var plain map[string]any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return nil, fmt.Errorf("decoding values: %w", err)
	}
	values, err := pre.Apply(plain, *meta)
	if err != nil {
		return nil, fmt.Errorf("resolving cel values: %w", err)
	}
	return values, nil
}

// localSource renders a chart from a directory on disk, such as a reagent's
// working copy: with claim's values, or the chart defaults if claim is nil.
type localSource struct {
	dir   string
	claim *revision.Claim
}

// Local renders the chart in dir with its defaults. Label is
// "<name>:<version> (local)".
func Local(dir string) Source { return localSource{dir: dir} }

// Render loads the chart from disk; the puller is unused. Its dependencies
// must already be built into charts/ (helm dependency build): a missing one
// is an error, never a silently partial render.
func (s localSource) Render(oci.Puller) (manifest, label string, err error) {
	raw, err := loader.Load(s.dir)
	if err != nil {
		return "", "", fmt.Errorf("loading chart from %s: %w", s.dir, err)
	}

	ch, ok := raw.(*chart.Chart)
	if !ok {
		return "", "", fmt.Errorf("%s is not a v2 helm chart", s.dir)
	}

	have := map[string]bool{}
	for _, d := range ch.Dependencies() {
		have[d.Name()] = true
	}

	var missing []string
	for _, d := range ch.Metadata.Dependencies {
		if !have[d.Name] {
			missing = append(missing, d.Name)
		}
	}

	if len(missing) > 0 {
		return "", "", fmt.Errorf("%s: dependencies %s missing in charts/, run helm dependency build", s.dir, strings.Join(missing, ", "))
	}

	overlay, meta := map[string]any(nil), renderMeta()
	if s.claim != nil {
		overlay, meta = claimInputs(*s.claim)
	}

	values, err := resolveCEL(ch, overlay, meta)
	if err != nil {
		return "", "", err
	}

	manifest, err = render.RenderWith(ch, values)
	if err != nil {
		return "", "", err
	}

	return manifest, ch.Name() + ":" + ch.Metadata.Version + " (local)", nil
}
