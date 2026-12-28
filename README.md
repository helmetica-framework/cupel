# Cupel

**Cupel**: a shallow, porous vessel used in assaying to separate precious metals and reveal their true content.

Cupel shows what a Helm chart change does to the Kubernetes manifests it produces, before that change reaches a cluster. Give it a before and an after (a published `oci://` chart, a chart on disk, or a claim in your cluster), and it renders both and shows the difference side by side in your terminal.

## Why

A version bump or values change is one line in Git. What it does to the rendered resources isn't visible there. Cupel shows the rendered result, so you review what a change does, not only what it says.

- **Reagent authors:** run `cupel` in a chart directory to see the latest release against your working copy before you publish.
- **Approvers:** `cupel ledger <claim>` shows a pending `ClaimRevision` against the deployed one, and approves it from the same screen.
- **Claim owners:** `cupel weigh <claim> <new version>` previews an upgrade with the claim's own values before you edit the claim.

Charts render client-side. The cluster is read only for claims and revisions, and written to only when you approve.

Documentation: https://docs.helmetica.io/cupel/

## Quickstart

```bash
go run . weigh \
  oci://ghcr.io/stefanprodan/charts/podinfo:6.5.0 \
  oci://ghcr.io/stefanprodan/charts/podinfo:6.6.0
```

Claim names complete with `tab` once shell completion is installed: `source <(cupel completion zsh)`.

## Development

```bash
make build
make test
make docs   # preview the docs
```
