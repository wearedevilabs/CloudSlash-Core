# CloudSlash CI/CD Integration Guide

Production-ready pipeline templates, automation workflows, and best practices to integrate automated infrastructure visibility, drift detection, and CEL policy enforcement into continuous integration and deployment pipelines.

---

## Directory Structure

```
integrations/ci-cd/
├── README.md               # Master guide (this document)
├── github-actions/         # GitHub Actions workflows & PR cost guards
├── gitlab/                 # GitLab CI pipeline templates & merge request checks
├── circleci/               # CircleCI config.yml recipes
├── jenkins/                # Jenkinsfile declarative pipeline
└── azure-devops/           # Azure DevOps pipeline (azure-pipelines.yml)
```

---

## Scanning Lifecycle in CI/CD

CloudSlash runs in CI/CD environments as an automated quality, compliance, and cost gatekeeper:

```mermaid
flowchart LR
    A[Pull Request / Commit] --> B[CI Runner]
    B --> C[cs scan --parallel]
    C --> D{Violation or Cost Regression?}
    D -- "Above Threshold / Critical Finding" --> E[Fail Pipeline & Post Annotation]
    D -- "Within Budget / Clean" --> F[Pass Pipeline & Record Snapshot]
```

### Operational Modes

| Mode | Trigger | Command Example | Use Case |
| :--- | :--- | :--- | :--- |
| **PR Quality & Cost Gate** | Pull Request / Merge Request | `cs scan --fail-on=critical --cost-threshold=200` | Prevents merging IaC, K8s, or DB changes that introduce critical waste or breach budgets. |
| **Drift & Waste Detection** | Scheduled Cron (Daily/Weekly) | `cs scan --waste --format=json --output=waste.json` | Uncovers orphaned volumes, idle compute, unattached IPs, and zombie workloads. |
| **Snapshot Baseline** | Merge to `main` | `cs diff --from=prev --to=latest` | Compares live infrastructure state against recorded baseline snapshots. |

---

## Supported CI/CD Platforms

### 1. GitHub Actions (`github-actions/`)
Use the official CloudSlash workflow templates:
* **PR Cost & Policy Guard**: [`github-actions/cloudslash-cost-guard.yml`](github-actions/cloudslash-cost-guard.yml)
* **Scheduled Drift Detector**: [`github-actions/cloudslash-drift-detection.yml`](github-actions/cloudslash-drift-detection.yml)
* **Minimal Run**: [`github-actions/cloudslash-simple.yml`](github-actions/cloudslash-simple.yml)

### 2. GitLab CI (`gitlab/`)
Drop [`.gitlab-ci.yml`](gitlab/.gitlab-ci.yml) into your GitLab repository:
* Merge Request widgets and status summaries.
* Automatic caching of plugin binaries in `.cloudslash-cache/`.

### 3. CircleCI (`circleci/`)
Include [`config.yml`](circleci/config.yml) in your `.circleci/` folder:
* Parameterized scan duration and severity thresholds.
* Test summary & artifact storage for JSON/SARIF scan reports.

### 4. Jenkins (`jenkins/`)
Use the declarative [`Jenkinsfile`](jenkins/Jenkinsfile):
* Multi-stage analysis (Discovery -> Analysis -> Verification -> Notification).
* Integration with Slack and MS Teams webhooks.

### 5. Azure DevOps (`azure-devops/`)
Import [`azure-pipelines.yml`](azure-devops/azure-pipelines.yml):
* Pull Request validation policies.
* Azure KeyVault secret integration and Azure CLI credential discovery.

---

## Best Practices

### 1. Use OIDC Federation (Zero Static Credentials)
Avoid storing static long-lived credentials in CI secrets.
* **AWS**: Use GitHub Actions OIDC (`aws-actions/configure-aws-credentials` with `role-to-assume`).
* **GCP**: Use Google Workload Identity Federation (`google-github-actions/auth`).
* **Azure**: Use Azure Federated Credentials (`azure/login` with OIDC).

### 2. Configure Failure Thresholds Intelligently
Prevent alert fatigue by combining severity levels and cost delta thresholds:
```bash
cs scan \
  --fail-on=critical \
  --cost-threshold=250
```

### 3. Publish Reports as Build Artifacts
Always export machine-readable reports so downstream tools (e.g. GitHub Code Scanning) can ingest them:
```bash
cs scan \
  --format=sarif --output=results.sarif \
  --format=json --output=results.json
```
