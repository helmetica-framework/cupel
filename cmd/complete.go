package cmd

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/helmetica-framework/cupel/pkg/revision"
)

// completionTimeout bounds each cluster request of a Tab press, which must not
// hang on an unreachable cluster.
const completionTimeout = 2 * time.Second

// completeVersions offers the versions claim can move to that match toComplete,
// newest first. Without a cluster it offers nothing.
func completeVersions(claim, toComplete string) []cobra.Completion {
	c, err := revision.NewClient(completionTimeout)
	if err != nil {
		return nil
	}

	versions, err := c.ClaimVersions(claim)
	if err != nil {
		return nil
	}

	return slices.DeleteFunc(versions, func(v string) bool { return !strings.HasPrefix(v, toComplete) })
}

// completeClaims offers the cluster's claims matching toComplete, each
// described by its revisions. An operand that is plainly an OCI ref or a path
// skips the cluster; no match (or no cluster) returns nothing, so the shell
// falls back to files under directive.
func completeClaims(cmd *cobra.Command, toComplete string, directive cobra.ShellCompDirective) ([]cobra.Completion, cobra.ShellCompDirective) {
	if strings.HasPrefix(toComplete, "oci:") || (toComplete != "" && strings.ContainsRune("./~", rune(toComplete[0]))) {
		return nil, directive
	}

	c, err := revision.NewClient(completionTimeout)
	if err != nil {
		return nil, directive
	}

	ns, _ := cmd.Flags().GetString("namespace")
	claims, err := c.ListClaims(cmd.Context(), resolveNamespace(ns))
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
