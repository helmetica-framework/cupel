// Package source turns a diff operand — an OCI chart ref or a cluster claim
// reference — into a renderable manifest, so any two sources diff through one
// code path.
package source

import (
	"fmt"
	"path/filepath"
	"strings"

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
}

// OCI renders an OCI chart ref with its defaults. Label is the ref.
func OCI(ref string) Source {
	return &chartSource{ref: ref, overlay: nil, label: ref}
}

// Claim renders a claim's chart with the claim's values overlaid. Label is
// "oci:version".
func Claim(c revision.Claim) Source {
	ref := c.OCI + ":" + c.Version
	return &chartSource{
		ref:     ref,
		overlay: c.Values,
		label:   ref,
	}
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

// Parse turns a weigh CLI operand into a Source: an "oci://"-prefixed operand
// is an OCI ref; ".", "./…", "../…" or an absolute path is a local chart
// directory; anything else is a claim reference handed to resolve (resolver
// errors surface unwrapped — they already name the operand). resolve must be
// non-nil unless no operand is a claim reference.
func Parse(operand string, resolve ClaimResolver) (Source, error) {
	if strings.HasPrefix(operand, "oci://") {
		return OCI(operand), nil
	}

	// ponytail: prefix rule, not os.Stat, so "instance/my-app" never turns
	// into a path just because a folder of that name happens to exist.
	if operand == "." || strings.HasPrefix(operand, "./") || strings.HasPrefix(operand, "../") || filepath.IsAbs(operand) {
		return Local(operand), nil
	}

	c, err := resolve(operand)
	if err != nil {
		return nil, err
	}

	return Claim(c), nil
}

// Render pulls the ref and renders it with the overlay; a nil overlay renders
// the chart defaults.
func (s *chartSource) Render(puller oci.Puller) (manifest, label string, err error) {
	chrt, err := puller.Pull(s.ref)
	if err != nil {
		return "", "", err
	}

	manifest, err = render.RenderWith(chrt, s.overlay)
	if err != nil {
		return "", "", err
	}

	return manifest, s.label, nil
}

// localSource renders a chart from a directory on disk, such as a reagent's
// working copy.
type localSource struct{ dir string }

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

	manifest, err = render.RenderWith(ch, nil)
	if err != nil {
		return "", "", err
	}

	return manifest, ch.Name() + ":" + ch.Metadata.Version + " (local)", nil
}
