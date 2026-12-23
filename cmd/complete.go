package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/helmetica-framework/cupel/pkg/revision"
)

// completeClaims offers the cluster's claims matching toComplete, each
// described by its revisions. An operand that is plainly an OCI ref or a path
// skips the cluster; no match (or no cluster) returns nothing, so the shell
// falls back to files under directive.
func completeClaims(cmd *cobra.Command, toComplete string, directive cobra.ShellCompDirective) ([]cobra.Completion, cobra.ShellCompDirective) {
	if strings.HasPrefix(toComplete, "oci:") || (toComplete != "" && strings.ContainsRune("./~", rune(toComplete[0]))) {
		return nil, directive
	}

	c, err := revision.NewClient()
	if err != nil {
		return nil, directive
	}

	// A Tab press must not hang on an unreachable cluster.
	ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Second)
	defer cancel()

	ns, _ := cmd.Flags().GetString("namespace")
	claims, err := c.ListClaims(ctx, resolveNamespace(ns))
	if err != nil {
		return nil, directive
	}

	var out []cobra.Completion
	for _, cl := range claims {
		if !strings.HasPrefix(cl.Operand, toComplete) {
			continue
		}
		desc := fmt.Sprintf("%d revisions", cl.Revisions)
		if cl.Pending > 0 {
			desc = fmt.Sprintf("%d pending", cl.Pending)
		}
		out = append(out, cobra.CompletionWithDesc(cl.Operand, desc))
	}
	return out, directive
}
