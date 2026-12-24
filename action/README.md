# CloudSlash GitHub Action

Run **CloudSlash Horizon** infrastructure waste checks and CEL policy gates in GitHub Actions.

> **Note:** This action currently lives inside `wearedevilabs/CloudSlash-Core/action`. Publishing it as a standalone GitHub Marketplace repository (`wearedevilabs/cloudslash-action`) is a planned follow-up.

## Shift-left Terraform Plan Scan (Pull Request)

CloudSlash evaluates Terraform plans using `cs scan --plan <tfplan.json>` (paired with optional `--rules` CEL policies).

```yaml
name: CloudSlash Plan Gate

on:
  pull_request:

permissions:
  contents: read
  pull-requests: write

jobs:
  cloudslash-plan:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      # Replace with your Terraform plan step that produces tfplan.json:
      # terraform show -json tfplan.binary > tfplan.json
      - name: Run CloudSlash Plan Scan
        uses: wearedevilabs/CloudSlash-Core/action@main
        with:
          plan-file: tfplan.json
          rules: policies/guardrails.yaml
          format: github-pr
          fail-on: critical
          post-comment: 'true'
```

## Scheduled Live Scan (SARIF + Code Scanning)

```yaml
name: CloudSlash Scheduled Scan

on:
  schedule:
    - cron: '0 6 * * *'

permissions:
  contents: read
  security-events: write

jobs:
  scan:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Run CloudSlash Scan
        id: cloudslash
        uses: wearedevilabs/CloudSlash-Core/action@main
        with:
          plugins: aws
          region: us-east-1
          format: sarif
          fail-on: none

      - name: Upload SARIF
        uses: github/codeql-action/upload-sarif@v4
        with:
          sarif_file: ${{ steps.cloudslash.outputs.report-file }}
```

## Inputs

| Input | Default | Description |
| :--- | :--- | :--- |
| `version` | `latest` | CloudSlash release tag to install (e.g. `v2.3.5` or `latest`). |
| `mode` | `scan` | `scan` (runs `cs scan`) or `plan` (runs `cs plan --file ...` when `plan-file` is empty). |
| `plan-file` | `""` | Path to `terraform show -json` output passed via `cs scan --plan`. |
| `rules` | `""` | Path to YAML CEL policy rules file passed via `--rules`. |
| `fail-on` | `critical` | Failure threshold: `critical`, `warning`, `cost`, or `none`. |
| `max-cost` | `""` | Maximum monthly USD cost budget when `fail-on: cost`. |
| `plugins` | `""` | Comma-separated plugin filter passed via `-p`. |
| `region` | `""` | Comma-separated regions passed via `--region`. |
| `format` | `github-pr` | Output format for `cs scan`: `github-pr`, `sarif`, `json`, `table`, `github-actions`. |
| `timeout` | `10m` | Maximum scan duration. |
| `allow-unsigned` | `false` | Allow unsigned plugins (`true` only for trusted custom plugins). |
| `post-comment` | `false` | Post the report as a PR comment on `pull_request` events. |
| `github-token` | `${{ github.token }}` | Token for GitHub release lookup and PR comments. |

## Outputs

| Output | Description |
| :--- | :--- |
| `report-file` | Path to the generated report file inside `$RUNNER_TEMP`. |
| `exit-code` | Exit code returned by `cs` (`0` when the gate passed, non-zero on violations). |

## Behavior

- Downloads the pre-built release archive matching the runner OS/arch from `wearedevilabs/CloudSlash-Core` releases and verifies its SHA-256 digest against `checksums.txt`. Falls back to building from source if Go is installed and the release download fails.
- Writes the report to `$GITHUB_STEP_SUMMARY` automatically.
- Posts a PR comment via `gh pr comment` when `post-comment: 'true'` on `pull_request` events.
- Fails the job with the original exit code if policy/gate violations exceed `fail-on`.
