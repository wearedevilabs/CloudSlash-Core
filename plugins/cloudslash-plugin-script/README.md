# cloudslash-plugin-script

Write a CloudSlash plugin as a plain script (Python, Bash or Node) instead of compiled Go.

The runtime looks for one of `scan.py`, `scan.sh`, `scan.js` or an executable named `scan` next to the plugin binary, runs it, and turns its JSON output into graph nodes. The script is read-only: it can report resources, but it cannot apply changes.

## Script contract

Print one JSON object to stdout and exit 0:

```json
{
  "provider": "myorg",
  "account": "demo",
  "resources": [
    {
      "id": "seat-old-contractor",
      "type": "license",
      "service": "saas",
      "region": "global",
      "cost_monthly": 25.0,
      "tags": {"owner": "unknown"},
      "properties": {"last_login_days": 190}
    }
  ]
}
```

| Field | Required | Notes |
| :--- | :---: | :--- |
| `provider` | no | Lowercased; defaults to `script` |
| `account` | no | Defaults to `local` |
| `resources[].id` | yes | Unique within provider, type and account |
| `resources[].type` | yes | For example `repository`, `license`, `disk` |
| `resources[].service` | no | Defaults to `resource` |
| `resources[].region` | no | Defaults to `global` |
| `resources[].cost_monthly` | no | Used for savings estimates |
| `resources[].tags` | no | String map |
| `resources[].properties` | no | Any extra JSON fields, kept on the node |

Plugin config values reach the script as environment variables named `CLOUDSLASH_<KEY>`. Anything the script prints to stderr is shown if it exits non-zero. A run is limited to 10 minutes.

## Try the example

```bash
python3 examples/scan.py            # prints the JSON above
```

To install it, build the runtime, copy it with `scan.py` and a `manifest.yaml` into `~/.cloudslash/plugins/<name>/`, then run `cs scan --allow-unsigned`. `cs plugin create` scaffolds the manifest for you.

## License

Apache-2.0
