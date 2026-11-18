# CEL Policy Engine Examples

CloudSlash supports the Common Expression Language (CEL) by Google for dynamic, high-throughput policy evaluation during infrastructure discovery and remediation.

## How Policies Work

Policies in `policies.yaml` are evaluated against each discovered resource's `EvaluationContext`:
- `id` (`string`): Resource CRN or ID
- `kind` (`string`): Resource type (e.g. `AWS::EC2::Instance`)
- `cost` (`double`): Estimated monthly cost in USD
- `tags` (`map<string, string>`): Key-value tags on the resource
- `traits` (`list<string>`): Inferred behavioral characteristics (e.g. `['idle', 'unattached']`)
- `intent` (`string`): Proposed action (`'SCAN'`, `'QUARANTINE'`, `'DELETE'`)
- `region` (`string`): Deployment region

## Enforcement Modes

- **`enforcing`**: Active policy. Actions like `block` will halt automated remediations or fail the pipeline step.
- **`shadow`**: Observation mode. The rule evaluates and emits telemetry/logs without blocking executions, allowing FinOps teams to test new rules safely.

## Running Policies with CloudSlash

```bash
cloudslash scan --rules ./examples/cel-policies/policies.yaml --fail-on high
```
