package cmd

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/revision"
	"github.com/helmetica-framework/cupel/pkg/source"
	"github.com/helmetica-framework/cupel/pkg/tui"
)

// weighSources renders a (before) and b (after) through the source abstraction
// and diffs them with engine. It returns each source's label (for the column
// headers) alongside the diff result. Progress is logged via slog as each
// (potentially slow, network-bound) render runs, before the TUI takes the
// screen.
func weighSources(a, b source.Source, puller oci.Puller, engine diff.Engine) (string, string, diff.Result, error) {
	slog.Info("rendering first chart")

	aMan, aLabel, err := a.Render(puller)
	if err != nil {
		return "", "", diff.Result{}, fmt.Errorf("rendering first chart: %w", err)
	}

	slog.Info("rendering second chart")

	bMan, bLabel, err := b.Render(puller)
	if err != nil {
		return "", "", diff.Result{}, fmt.Errorf("rendering second chart: %w", err)
	}

	res, err := engine.Diff(diff.Rendered{
		Manifest: aMan,
		Ref:      aLabel,
	}, diff.Rendered{
		Manifest: bMan,
		Ref:      bLabel,
	})
	if err != nil {
		return "", "", diff.Result{}, err
	}

	return aLabel, bLabel, res, nil
}

// weigh parses the operands a and b and weighs them against each other. A
// <kind>/<name> operand resolves to its cluster claim in namespace (or the
// kubeconfig one), and the other operand then renders with that claim's values.
// The cluster is dialled lazily, so pure oci:// or local weighs never touch it.
func weigh(ctx context.Context, a, b, namespace string, puller oci.Puller, eng diff.Engine) (string, string, diff.Result, error) {
	resolve := func(operand string) (revision.Claim, error) {
		c, err := revision.NewClient(0)
		if err != nil {
			return revision.Claim{}, err
		}

		return c.LoadClaim(ctx, operand, resolveNamespace(namespace))
	}

	srcA, srcB, err := source.ParsePair(a, b, resolve)
	if err != nil {
		return "", "", diff.Result{}, err
	}

	return weighSources(srcA, srcB, puller, eng)
}

// newWeighCmd builds the weigh command: a static side-by-side diff of two
// sources, each an OCI chart ref ("oci://…"), a local chart directory or a
// cluster claim reference ("<kind>/<name>"), or a bare version of the other
// side's claim, auto-detected by source.ParsePair.
func newWeighCmd(puller oci.Puller) *cobra.Command {
	var engineName, namespace string
	cmd := &cobra.Command{
		Use:   "weigh <A> <B>",
		Short: "Balance one source against another and see which way it tips.",
		Long: "Balance one source against another and see which way it tips.\n\n" +
			"Each operand is an oci:// chart ref, a local chart directory or a claim\n" +
			"(<resource>[.<group>]/<name>). Next to a claim, the other side renders with the\n" +
			"claim's values, and may be just a version of the claim's chart.",
		Example: "  cupel weigh podinfo/my-app 6.7.0",
		Args:    cobra.ExactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) >= 2 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			claims, directive := completeClaims(cmd, toComplete, cobra.ShellCompDirectiveDefault)
			if len(args) == 0 || !source.IsClaim(args[0]) {
				return claims, directive
			}
			// Versions come newest first; keep the shell from sorting them.
			return append(completeVersions(args[0], toComplete), claims...), directive | cobra.ShellCompDirectiveKeepOrder
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			eng, err := diff.Get(engineName)
			if err != nil {
				return err
			}

			aLabel, bLabel, result, err := weigh(cmd.Context(), args[0], args[1], namespace, puller, eng)
			if err != nil {
				return err
			}

			return tui.Run(aLabel, bLabel, result)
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
	RootCmd.AddCommand(newWeighCmd(puller))
}
