package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/tui"
)

// defaultRegistry is where a reagent's releases are looked up unless its
// Chart.yaml names another registry in registryAnnotation.
const defaultRegistry = "oci://ghcr.io/helmetica-framework"

// registryAnnotation is the Chart.yaml annotation naming the registry a reagent
// is pushed to, without the chart name (the REGISTRY in a reagent's Justfile).
const registryAnnotation = "bundle.helmetica.io/registry"

var RootCmd = newRootCmd()

// newRootCmd builds the root command. Inside a reagent (a Chart.yaml in the
// working directory) it weighs the latest release against the working copy;
// elsewhere it prints help.
func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cupel",
		Short: "cupel compares Helm release revisions.",
		Long: "cupel compares Helm release revisions.\n\n" +
			"Run without arguments inside a reagent to weigh its latest release against\n" +
			"the working copy.",
		Args: cobra.NoArgs,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			cmd.SilenceUsage = true
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			puller, err := oci.NewRegistryPuller()
			if err != nil {
				return err
			}

			a, b, status := reagentOperands(puller.LatestTag)
			if a == "" {
				return cmd.Help()
			}
			if status != "" {
				return errors.New(status)
			}

			eng, err := diff.Get("linewise")
			if err != nil {
				return err
			}

			aLabel, bLabel, res, err := weigh(cmd.Context(), a, b, "", puller, eng)
			if err != nil {
				return err
			}

			return tui.Run(aLabel, bLabel, res)
		},
	}
	return cmd
}

// reagentOperands returns the weigh operands for the reagent in the working
// directory: its latest release (A) and the working copy (B). Outside a chart
// directory all three are empty; when the release lookup fails, A names the
// repository without a tag and status says why.
func reagentOperands(latestTag func(repo string) (string, error)) (a, b, status string) {
	raw, err := os.ReadFile("Chart.yaml")
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", ""
	}

	var meta struct {
		Name        string
		Annotations map[string]string
	}
	if err == nil {
		err = yaml.Unmarshal(raw, &meta)
	}
	if err == nil && meta.Name == "" {
		err = errors.New("no name")
	}
	if err != nil {
		return "", "", fmt.Sprintf("reading Chart.yaml: %v", err)
	}

	registry := meta.Annotations[registryAnnotation]
	if registry == "" {
		registry = defaultRegistry
	}
	// The scheme is optional in the annotation, but source.ParsePair needs it.
	repo := "oci://" + strings.Trim(strings.TrimPrefix(registry, "oci://"), "/") + "/" + meta.Name

	tag, err := latestTag(repo)
	if err != nil {
		return repo, ".", fmt.Sprintf("%v\nIf this reagent is released to another registry, set the annotation %s in Chart.yaml", err, registryAnnotation)
	}

	return repo + ":" + tag, ".", ""
}

func Execute() {
	lifetimeCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := RootCmd.ExecuteContext(lifetimeCtx); err != nil {
		os.Exit(1)
	}
}
