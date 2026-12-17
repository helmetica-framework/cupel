package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/revision"
	"github.com/helmetica-framework/cupel/pkg/tui"
)

// reagentRegistry is where reagents publish their releases (the REGISTRY in a
// reagent's Justfile).
const reagentRegistry = "oci://ghcr.io/helmetica-framework"

var RootCmd = newRootCmd()

// newRootCmd builds the root command. Without arguments it opens the home
// screen; inside a reagent (a Chart.yaml in the working directory) it first
// weighs the latest release against the working copy.
func newRootCmd() *cobra.Command {
	var namespace string
	cmd := &cobra.Command{
		Use:   "cupel",
		Short: "cupel compares Helm release revisions.",
		Long: "cupel compares Helm release revisions.\n\n" +
			"Run without arguments to open the interactive home screen. Inside a reagent\n" +
			"it opens on the latest release weighed against the working copy.",
		Args: cobra.NoArgs,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			cmd.SilenceUsage = true
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// Charts render while the TUI owns the screen: helm's log.Printf
			// calls and weighSources' progress logs would scribble over it.
			log.SetOutput(io.Discard)
			slog.SetDefault(slog.New(slog.DiscardHandler))

			puller, err := oci.NewRegistryPuller()
			if err != nil {
				return err
			}

			eng, err := diff.Get("linewise")
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			home := tui.Home{
				Weigh: func(a, b string) (tea.Model, error) {
					aLabel, bLabel, res, err := weigh(ctx, a, b, namespace, puller, eng)
					if err != nil {
						return nil, err
					}
					return tui.New(aLabel, bLabel, res), nil
				},
				Claims: func() ([]revision.ClaimRef, error) {
					c, err := revision.NewClient()
					if err != nil {
						return nil, err
					}
					// An unreachable cluster must not leave the lookup hanging.
					ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					return c.ListClaims(ctx, resolveNamespace(namespace))
				},
				Ledger: func(operand string) (tea.Model, error) {
					claim, revs, approve, err := loadLedger(ctx, operand, namespace)
					if err != nil {
						return nil, err
					}
					return tui.NewRevisions(claim, revs, puller, eng, approve), nil
				},
			}
			home.A, home.B, home.Status = reagentOperands(puller)
			home.Auto = home.A != "" && home.Status == ""

			return tui.RunHome(home)
		},
	}
	cmd.Flags().StringVarP(&namespace, "namespace", "n", "", "namespace for claims (defaults to the kubeconfig context namespace)")
	return cmd
}

// reagentOperands returns the weigh operands for the reagent in the working
// directory: its latest release (A) and the working copy (B). Outside a chart
// directory all three are empty; when the release lookup fails, A names the
// repository without a tag and status says why.
func reagentOperands(p *oci.RegistryPuller) (a, b, status string) {
	raw, err := os.ReadFile("Chart.yaml")
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", ""
	}

	var meta struct{ Name string }
	if err == nil {
		err = yaml.Unmarshal(raw, &meta)
	}
	if err == nil && meta.Name == "" {
		err = errors.New("no name")
	}
	if err != nil {
		return "", "", fmt.Sprintf("reading Chart.yaml: %v", err)
	}

	repo := reagentRegistry + "/" + meta.Name

	tag, err := p.LatestTag(repo)
	if err != nil {
		return repo, ".", err.Error()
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
