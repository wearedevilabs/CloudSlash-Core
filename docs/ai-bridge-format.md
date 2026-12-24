# CloudSlash Any-AI Bridge Format Specification (v1)

This document defines the exact wire format implemented by `cloudslash/pkg/aibridge/`
so CloudSlash Core (Go) and CloudSlash SaaS (`src/lib/aibridge.ts`) stay byte-compatible
with zero LLM API keys required.

## 1. Capsule ID & Persistence

- **Capsule ID pattern:** `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$` (Core generates `cap_<12 hex chars>`).
- **Local mapping file:** `~/.cloudslash/ai/capsules/<capsule_id>.json`
  - Directory permissions: `0700`
  - File permissions: `0600`
- **Mapping JSON schema:**
  ```json
  {
    "version": 1,
    "capsule_id": "cap_a1b2c3d4e5f6",
    "created_at": "2026-12-24T20:00:00Z",
    "redacted": true,
    "question": "what is my biggest waste?",
    "resources": { "res-1": "crn:devi:aws:us-east-1:ec2:volume:123456789012:vol-0abc1234" },
    "accounts": { "acct-1": "123456789012" },
    "emails": { "email-1": "alice@example.invalid" },
    "ips": { "ip-1": "10.20.30.40" },
    "values": { "val-1": "Alice Smith" },
    "res_to_alias": { "crn:devi:aws:us-east-1:ec2:volume:123456789012:vol-0abc1234": "res-1" }
  }
  ```

## 2. Pseudonymization Rules (Enabled by Default)

Unless the user explicitly opts into `--no-redact`, apply these deterministic,
per-capsule replacements (first-seen order gets index `1`, `2`, ...):

| Data Class | Prefix | Rule |
|------------|--------|------|
| Resource CRN / ID | `res-<n>` | Each unique CRN gets a stable `res-<n>`. Redacted CRNs rewrite account & ID segments: `crn:devi:<provider>:<region>:<service>:<kind>:<acct-n>:<res-n>`. Known resource IDs (`len >= 4`) are also replaced inside free text and ARNs. |
| Account ID | `acct-<n>` | CRN account segments, 12-digit account IDs inside ARNs (`arn:<part>:<svc>:<region>:(\d{12}):...`), registered non-12-digit account strings (`len >= 3`), and standalone 12-digit numbers. |
| Email address | `email-<n>` | Case-insensitive match (`[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`), normalized lowercase in the reverse map. |
| IP address | `ip-<n>` | IPv4 dotted-quads and IPv6 addresses containing at least one hex group (bare `::` is intentionally skipped to avoid corrupting `AWS::S3::Bucket`). |
| Sensitive tag values | `val-<n>` | Tag values whose key contains any of: `email`, `owner`, `user`, `assignee`, `member`, `contact`, `creator`, `author`, `account`, `tenant`, `principal`, `secret`, `token`, `key`, `password`, `passwd`, `cred`, `ip`, `host`, `domain`, `arn` (when not already replaced by a pattern above). |

Free-text strings in `question`, `reason`, `suggested_action`, and `active_policies`
always pass through text redaction.

## 3. Capsule Context JSON & Prompt Envelope

- **Default budget:** `max_chars = 6000` (minimum clamp: `800`).
- **Deterministic sorting:** waste findings first, then security findings, then descending `monthly_cost_usd`, then ascending real CRN.
- **Truncation:** If the rendered prompt exceeds `max_chars`, set `"truncated": true`, trim `active_policies` down to at most 5 entries if needed, then binary-search the maximum prefix of `findings` that fits inside `max_chars`.

### Context JSON Schema

```json
{
  "version": 1,
  "capsule_id": "cap_a1b2c3d4e5f6",
  "redacted": true,
  "question": "what is my biggest waste?",
  "summary": {
    "node_count": 2,
    "edge_count": 1,
    "waste_count": 1,
    "security_finding_count": 0,
    "policy_blocked_count": 0,
    "monthly_spend_usd": 109,
    "recoverable_monthly_usd": 64,
    "providers": { "aws": 1, "saas": 1 },
    "services": { "ec2": 1, "license": 1 }
  },
  "findings": [
    {
      "resource": "res-1",
      "provider": "aws",
      "region": "us-east-1",
      "service": "ec2",
      "kind": "volume",
      "monthly_cost_usd": 64,
      "is_waste": true,
      "security_finding": false,
      "policy_blocked": false,
      "risk_score": 70,
      "reason": "Unattached volume in acct-1",
      "suggested_action": "delete",
      "inbound_deps": 0,
      "outbound_deps": 0,
      "tags": { "env": "staging", "owner": "email-1" }
    }
  ],
  "total_findings": 2,
  "truncated": false,
  "active_policies": ["rule-id (block): description"]
}
```

### Prompt Envelope (exact wording)

```text
You are advising on a local CloudSlash infrastructure snapshot.
Privacy note: identifiers in this capsule are pseudonymized unless unredacted by the user.

Capsule ID: <capsule_id>
Question: <redacted question>

Context JSON:
```json
<pretty-printed Context JSON (2-space indent)>
```

Reply with a brief explanation followed by EXACTLY ONE fenced ```cloudslash JSON block matching this schema:
{
  "capsule_id": "<capsule_id>",
  "type": "query" | "explain" | "propose_plan",
  "explanation": "short summary (for explain)",
  "query": { "provider": "", "region": "", "text": "", "waste_only": true, "min_cost": 0, "limit": 25 },
  "plan": {
    "items": [
      { "resource": "res-1", "action": "quarantine" | "delete" | "resize" | "tag", "reason": "...", "est_monthly_savings": 0 }
    ]
  }
}
Rules: include only fields relevant to "type", use exact resource aliases from Context JSON, and never invent resource IDs.
```

## 4. AI Response Block (` ```cloudslash `)

- Extract using a line-based fence scanner matching opening lines equal to ```` ```cloudslash ```` (with optional trailing whitespace) and closing lines equal to ```` ``` ````.
- **Cardinality:** Must contain **EXACTLY 1** block (0 or >1 is a hard error).
- **Strict JSON parsing:** Disallow unknown fields, reject trailing JSON tokens.
- **Validation rules:**
  - `capsule_id`: required, must match capsule ID pattern and match a saved mapping file.
  - `type`: required, one of `"query"`, `"explain"`, `"propose_plan"`.
  - When `type == "explain"`: `explanation` must be non-empty after trim.
  - When `type == "query"`: `query` object required; `0 <= query.limit <= 100`.
  - When `type == "propose_plan"`: `plan.items` must be non-empty; each item requires:
    - `resource`: non-empty pseudonym (e.g. `res-1`) or redacted CRN whose trailing segment matches a key in `mapping.resources` (exact real CRNs accepted only when present in the mapping). Unknown references are **dropped with a warning** and never guessed.
    - `action`: one of `"quarantine"`, `"delete"`, `"resize"`, `"tag"`.
    - `est_monthly_savings`: finite number `>= 0`.
- **Execution safety:** `propose_plan` NEVER executes. Core compiles valid items through `remediation.BuildPlanFromCandidates`, evaluates `guardrail.PolicyEvaluator.EvaluateWithViolations`, prints a dry-run table, writes `~/.cloudslash/ai/plans/<plan_id>.json` (mode `0600`), and prints `cs remediate --file <path> --dry-run`.

## 5. Browser Chat URL Builder

| Target | Pre-filled URL Prefix | Fallback Site URL | Notes |
|--------|-----------------------|-------------------|-------|
| `chatgpt` | `https://chatgpt.com/?q=` | `https://chatgpt.com/` | URL-encoded query param |
| `claude` | `https://claude.ai/new?q=` | `https://claude.ai/` | URL-encoded query param |
| `perplexity` | `https://www.perplexity.ai/search?q=` | `https://www.perplexity.ai/` | URL-encoded query param |
| `gemini` | — | `https://gemini.google.com/` | Always `clipboardFallback = true` |

If `len(prefix + encodeURIComponent(prompt)) > 7000`, return the bare fallback site URL with `clipboardFallback = true`.

## 6. AI Plugin Authoring Blocks (` ```cloudslash-plugin `)

Used by `cs plugin create <name> --ai "<desc>"` and `cs plugin create <name> --from-paste [file|-]`.

- Opening fence forms accepted:
  - ```` ```cloudslash-plugin scan.py ````
  - ```` ```cloudslash-plugin filename=scan.py ```` (also accepts `file=`, `path=`, `name=`)
  - First line inside block: `# file: scan.py` or `filename: scan.py`
- **Strict filename allowlist (no exceptions):**
  - `scan.py` (written `0755`)
  - `scan.sh` (written `0755`)
  - `scan.js` (written `0755`)
  - `manifest.yaml` (written `0644`)
  - `README.md` (written `0644`)
- **Rejected unconditionally:** `..`, `/`, `\`, subdirectories, duplicate filenames, missing headers, or any filename outside the allowlist.
- Core runs `validatePluginDir` automatically after writing valid files.
