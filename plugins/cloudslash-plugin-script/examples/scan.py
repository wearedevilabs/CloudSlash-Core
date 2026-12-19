#!/usr/bin/env python3
"""Minimal CloudSlash script plugin: report a few resources as JSON on stdout."""
import json

resources = [
    {"id": "repo-legacy-api", "type": "repository", "service": "git",
     "region": "global", "cost_monthly": 0,
     "tags": {"owner": "platform"},
     "properties": {"last_push_days": 410, "archived": False}},
    {"id": "seat-old-contractor", "type": "license", "service": "saas",
     "region": "global", "cost_monthly": 25.0,
     "tags": {"owner": "unknown"},
     "properties": {"last_login_days": 190}},
]

print(json.dumps({"provider": "myorg", "account": "demo", "resources": resources}))
