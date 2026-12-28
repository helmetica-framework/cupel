package cmd

import (
	"context"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/revision"
	"github.com/helmetica-framework/cupel/pkg/tui"
)

// loadLedger fetches the claim named by operand and its revisions, and returns
// an approve func that writes approvals back to the cluster. It errors when the
// claim has no revisions.
func loadLedger(ctx context.Context, operand, namespace string) (revision.Claim, []revision.Revision, func(string, time.Time) error, error) {
	c, err := revision.NewClient(0)
	if err != nil {
		return revision.Claim{}, nil, nil, err
	}

	ns := resolveNamespace(namespace)

	claim, err := c.LoadClaim(ctx, operand, ns)
	if err != nil {
		return revision.Claim{}, nil, nil, err
	}

	revs, err := c.LoadRevisions(ctx, ns, claim.UID)
	if err != nil {
		return revision.Claim{}, nil, nil, err
	}

	if len(revs) == 0 {
		return revision.Claim{}, nil, nil, fmt.Errorf("no revisions for claim %s in ns %s", operand, ns)
	}

	approve := func(name string, t time.Time) error {
		return c.Approve(ctx, ns, name, t)
	}

	return claim, revs, approve, nil
}

// newLedgerCmd builds the ledger command: an interactive browser that diffs a
// claim instance's ClaimRevisions against the deployed (newest approved)
// revision, opening the
// revision TUI. The single operand names the claim
// (<resource>[.<group>]/<name>, resolved in-cluster); -n overrides the
// kubeconfig context namespace.
func newLedgerCmd(puller oci.Puller) *cobra.Command {
	var engineName, namespace string
	cmd := &cobra.Command{
		Use:   "ledger <resource>[.<group>]/<name>",
		Short: "Leaf through a claim's revisions in the cluster.",
		Args: cobra.MatchAll(cobra.ExactArgs(1), func(cmd *cobra.Command, args []string) error {
			// Mirrors LoadClaim's shape check so anything cobra accepts the
			// client accepts too (k8s names cannot contain "/").
			if parts := strings.Split(args[0], "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				return fmt.Errorf("operand %q must be <resource>[.<group>]/<name>, e.g. instance/my-app or instances.podinfo.helmetica-bundles.io/my-app", args[0])
			}
			return nil
		}),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) >= 1 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completeClaims(cmd, toComplete, cobra.ShellCompDirectiveNoFileComp)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// helm.sh/helm/v4/pkg/chart/common/util contains some log.Printf calls that pollute the TUI
			log.SetOutput(io.Discard)

			eng, err := diff.Get(engineName)
			if err != nil {
				return err
			}

			claim, revs, approve, err := loadLedger(cmd.Context(), args[0], namespace)
			if err != nil {
				return err
			}

			return tui.RunRevisions(claim, revs, puller, eng, approve)
		},
	}
	cmd.Flags().StringVarP(&namespace, "namespace", "n", "", "namespace (defaults to the kubeconfig context namespace)")
	// hidden engine seam; defaults to "linewise", not advertised yet.
	cmd.Flags().StringVar(&engineName, "engine", "linewise", "diff engine")
	_ = cmd.Flags().MarkHidden("engine")
	return cmd
}

func init() {
	puller, err := oci.NewRegistryPuller()
	cobra.CheckErr(err)
	RootCmd.AddCommand(newLedgerCmd(puller))
}
