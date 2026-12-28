package revision

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	chrysov1 "github.com/helmetica-framework/chrysopoeia/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/openapi3"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"
)

// Client loads claims and revisions from a cluster and writes approvals back.
type Client struct {
	kube client.Client
	// schemas serves the cluster's OpenAPI documents, for ClaimVersions.
	schemas openapi3.Root
}

// NewClient connects to the cluster the environment points at (KUBECONFIG,
// ~/.kube/config, or in-cluster) with the chrysopoeia types registered.
// timeout bounds each request; 0 means none.
func NewClient(timeout time.Duration) (*Client, error) {
	scheme := runtime.NewScheme()
	utilruntime.Must(chrysov1.AddToScheme(scheme))

	cfg, err := config.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("getting config for kube client: %w", err)
	}

	if timeout > 0 {
		cfg.Timeout = timeout
	}

	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, fmt.Errorf("initializing kube client: %w", err)
	}

	disco, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("initializing discovery client: %w", err)
	}

	return &Client{
		kube:    c,
		schemas: openapi3.NewRoot(disco.OpenAPIV3()),
	}, nil
}

// claimGVK resolves a "<resource>[.<group>]/<name>" claim operand to the kind
// it names in the cluster, and the claim's name.
func (c *Client) claimGVK(operand string) (schema.GroupVersionKind, string, error) {
	split := strings.Split(operand, "/")

	if len(split) != 2 {
		return schema.GroupVersionKind{}, "", fmt.Errorf("wrong shape for claim parameter, want: kind.group/name have: %s", operand)
	}

	kind, group, _ := strings.Cut(split[0], ".")

	gvk, err := c.kube.RESTMapper().KindFor(schema.GroupVersionResource{Resource: kind, Group: group})
	if err != nil {
		return schema.GroupVersionKind{}, "", fmt.Errorf("getting gvk for claim of kind %s: %w", kind, err)
	}

	return gvk, split[1], nil
}

// ClaimVersions returns the chart versions the claim named by operand can be
// set to, newest first: the enum chrysopoeia keeps on spec.version of the
// claim's CRD. It is read from the cluster's OpenAPI document, which claim
// owners may read even when they may not read CRDs.
func (c *Client) ClaimVersions(operand string) ([]string, error) {
	gvk, _, err := c.claimGVK(operand)
	if err != nil {
		return nil, err
	}

	doc, err := c.schemas.GVSpecAsMap(gvk.GroupVersion())
	if err != nil {
		return nil, fmt.Errorf("getting schema of %s: %w", gvk.Kind, err)
	}

	schemas, _, err := unstructured.NestedMap(doc, "components", "schemas")
	if err != nil {
		return nil, fmt.Errorf("reading schema of %s: %w", gvk.Kind, err)
	}

	// The document's keys end in ".<version>.<Kind>"; the group is reversed in
	// front, and is the same for every claim kind in the document.
	for key, s := range schemas {
		if !strings.HasSuffix(key, "."+gvk.Version+"."+gvk.Kind) {
			continue
		}
		props, ok := s.(map[string]any)
		if !ok {
			continue
		}
		versions, found, err := unstructured.NestedStringSlice(props, "properties", "spec", "properties", "version", "enum")
		if err != nil {
			return nil, fmt.Errorf("reading versions of %s: %w", gvk.Kind, err)
		}
		if found {
			return versions, nil
		}
	}

	return nil, nil
}

// LoadClaim fetches the claim instance named by operand in ns. Operand form is
// "<resource>[.<group>]/<name>" (kubectl-style): bare resource works when
// unambiguous across groups; qualified form ("instances.podinfo.helmetica-bundles.io/my-app")
// disambiguates when multiple groups share the same resource name. The kind
// segment resolves through the cluster's RESTMapper to one of chrysopoeia's
// dynamically generated CRDs, so the instance is read as unstructured. The
// returned Claim carries spec.ociUrl/version/values plus the instance UID that
// its ClaimRevisions name as controller owner.
func (c *Client) LoadClaim(ctx context.Context, operand, ns string) (Claim, error) {
	gvk, name, err := c.claimGVK(operand)
	if err != nil {
		return Claim{}, err
	}

	u := unstructured.Unstructured{}
	u.SetGroupVersionKind(gvk)

	err = c.kube.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, &u)
	if err != nil {
		return Claim{}, fmt.Errorf("getting claim %s: %w", operand, err)
	}

	claim := Claim{
		UID:         u.GetUID(),
		APIVersion:  u.GetAPIVersion(),
		Kind:        u.GetKind(),
		Name:        u.GetName(),
		Namespace:   u.GetNamespace(),
		Labels:      u.GetLabels(),
		Annotations: u.GetAnnotations(),
	}

	var found bool

	claim.OCI, found, err = unstructured.NestedString(u.Object, "spec", "ociUrl")
	if err != nil || !found {
		return Claim{}, fmt.Errorf("claim %s has no usable spec.ociUrl (found=%t): %v", operand, found, err)
	}

	claim.Version, found, err = unstructured.NestedString(u.Object, "spec", "version")
	if err != nil || !found {
		return Claim{}, fmt.Errorf("claim %s has no usable spec.version (found=%t): %v", operand, found, err)
	}

	// values is optional: absent means "no overlay" (nil map, no error); only a
	// present-but-wrong-typed value errors.
	claim.Values, _, err = unstructured.NestedMap(u.Object, "spec", "values")
	if err != nil {
		return Claim{}, fmt.Errorf("getting values from claim %s: %w", operand, err)
	}

	return claim, nil
}

// LoadRevisions lists the ClaimRevisions in ns that are controller-owned by
// the instance with the given UID, sorted oldest-first by creation timestamp
// (name breaks ties for a stable order).
func (c *Client) LoadRevisions(ctx context.Context, ns string, owner types.UID) ([]Revision, error) {
	revList := &chrysov1.ClaimRevisionList{}

	err := c.kube.List(ctx, revList, &client.ListOptions{Namespace: ns})
	if err != nil {
		return nil, fmt.Errorf("listing revision in %s: %w", ns, err)
	}

	filtered := []Revision{}

	for _, rev := range revList.Items {
		oref := metav1.GetControllerOf(&rev)

		if oref != nil && oref.UID == owner {
			converted, err := fromClaimRevision(rev)
			if err != nil {
				return nil, err
			}

			filtered = append(filtered, converted)
		}
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Created.Equal(filtered[j].Created) {
			return filtered[i].Name < filtered[j].Name
		}
		return filtered[i].Created.Before(filtered[j].Created)
	})

	return filtered, nil
}

// ClaimRef names a claim found in the cluster, as a ready-to-use
// "<kind>.<group>/<name>" operand, with how many revisions it has and how
// many of those still await approval.
type ClaimRef struct {
	Operand   string
	Revisions int
	Pending   int
}

// ListClaims finds the claims in ns through their revisions: every
// ClaimRevision names its claim as controller owner, so grouping by owner
// yields each claim with revisions, without knowing the generated claim CRDs.
// Sorted by operand.
func (c *Client) ListClaims(ctx context.Context, ns string) ([]ClaimRef, error) {
	revList := &chrysov1.ClaimRevisionList{}
	if err := c.kube.List(ctx, revList, &client.ListOptions{Namespace: ns}); err != nil {
		return nil, fmt.Errorf("listing revisions in %s: %w", ns, err)
	}

	byOwner := map[types.UID]*ClaimRef{}
	for _, rev := range revList.Items {
		oref := metav1.GetControllerOf(&rev)
		if oref == nil {
			continue
		}

		ref, ok := byOwner[oref.UID]
		if !ok {
			gv, err := schema.ParseGroupVersion(oref.APIVersion)
			if err != nil {
				return nil, fmt.Errorf("owner of revision %s: %w", rev.Name, err)
			}
			// Lowercased kind is the CRD's default singular resource name,
			// which LoadClaim's RESTMapper lookup resolves.
			ref = &ClaimRef{Operand: strings.ToLower(oref.Kind) + "." + gv.Group + "/" + oref.Name}
			byOwner[oref.UID] = ref
		}

		ref.Revisions++
		if rev.Spec.ApprovedAt == nil {
			ref.Pending++
		}
	}

	claims := make([]ClaimRef, 0, len(byOwner))
	for _, ref := range byOwner {
		claims = append(claims, *ref)
	}
	sort.Slice(claims, func(i, j int) bool { return claims[i].Operand < claims[j].Operand })

	return claims, nil
}

// Approve stamps spec.approvedAt on the named ClaimRevision with a merge
// patch, leaving the rest of the spec untouched.
func (c *Client) Approve(ctx context.Context, ns, name string, t time.Time) error {
	ir := &chrysov1.ClaimRevision{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}}

	patch := fmt.Appendf(nil, `{"spec":{"approvedAt":%q}}`, t.UTC().Format(time.RFC3339))

	return c.kube.Patch(ctx, ir, client.RawPatch(types.MergePatchType, patch))
}

// fromClaimRevision reduces a typed ClaimRevision to the fields cupel
// renders and diffs. spec.values is optional JSON in Raw; empty Raw means "no
// overlay". Errors name the revision.
func fromClaimRevision(ir chrysov1.ClaimRevision) (Revision, error) {
	var values map[string]any

	if len(ir.Spec.Values.Raw) > 0 {
		err := json.Unmarshal(ir.Spec.Values.Raw, &values)
		if err != nil {
			return Revision{}, fmt.Errorf("parsing values of revision %s: %w", ir.GetName(), err)
		}
	}

	rev := Revision{
		Name:    ir.GetName(),
		Created: ir.GetCreationTimestamp().Time,
		OCI:     ir.Spec.OCIUrl,
		Version: ir.Spec.Version,
		Values:  values,
	}

	if ir.Spec.ApprovedAt != nil {
		rev.ApprovedAt = &ir.Spec.ApprovedAt.Time
	}

	return rev, nil
}
