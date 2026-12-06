#!/usr/bin/env python3
"""
Comprehensive API Parity Auditor
Compares responses between Python (FastAPI on :8000) and Go (Chi on :8085).
Outputs JSON report and Markdown audit summary.
"""

import json
import sys
import time
import urllib.request
import urllib.error
from typing import Any, Dict, List, Optional, Tuple

PYTHON_BASE = "http://127.0.0.1:8000"
GO_BASE = "http://127.0.0.1:8085"


def get_header(headers: Dict[str, str], name: str) -> str:
    name_lower = name.lower()
    for k, v in headers.items():
        if k.lower() == name_lower:
            return v
    return ""


def fetch(url: str, method: str = "GET", headers: Optional[Dict[str, str]] = None, body: Optional[bytes] = None) -> Tuple[int, Dict[str, str], Any]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=10) as resp:
            status = resp.status
            resp_headers = dict(resp.headers)
            raw = resp.read()
            ct = get_header(resp_headers, "Content-Type")
            if "application/json" in ct:
                try:
                    data = json.loads(raw.decode("utf-8"))
                except Exception:
                    data = raw.decode("utf-8")
            else:
                data = raw
            return status, resp_headers, data
    except urllib.error.HTTPError as e:
        status = e.code
        resp_headers = dict(e.headers)
        raw = e.read()
        ct = get_header(resp_headers, "Content-Type")
        if "application/json" in ct:
            try:
                data = json.loads(raw.decode("utf-8"))
            except Exception:
                data = raw.decode("utf-8")
        else:
            data = raw.decode("utf-8", errors="replace")
        return status, resp_headers, data
    except Exception as e:
        return 0, {}, str(e)


def compare_schemas(py_val: Any, go_val: Any, path: str = "") -> List[str]:
    diffs = []
    if type(py_val) != type(go_val):
        if isinstance(py_val, (int, bool)) and isinstance(go_val, (int, bool)):
            diffs.append(f"Type difference at '{path}': Python={type(py_val).__name__} ({py_val}), Go={type(go_val).__name__} ({go_val})")
        elif py_val is None or go_val is None:
            diffs.append(f"Nullability difference at '{path}': Python={'null' if py_val is None else type(py_val).__name__}, Go={'null' if go_val is None else type(go_val).__name__}")
        else:
            diffs.append(f"Type mismatch at '{path}': Python={type(py_val).__name__}, Go={type(go_val).__name__}")
        return diffs

    if isinstance(py_val, dict):
        py_keys = set(py_val.keys())
        go_keys = set(go_val.keys())
        missing_in_go = py_keys - go_keys
        extra_in_go = go_keys - py_keys
        if missing_in_go:
            diffs.append(f"Missing field(s) in Go at '{path}': {sorted(list(missing_in_go))}")
        if extra_in_go:
            diffs.append(f"Extra field(s) in Go at '{path}': {sorted(list(extra_in_go))}")
        for k in py_keys.intersection(go_keys):
            subpath = f"{path}.{k}" if path else k
            diffs.extend(compare_schemas(py_val[k], go_val[k], subpath))
    elif isinstance(py_val, list):
        if py_val and go_val:
            diffs.extend(compare_schemas(py_val[0], go_val[0], f"{path}[0]"))
        elif (not py_val) != (not go_val):
            diffs.append(f"Empty list mismatch at '{path}': Python len={len(py_val)}, Go len={len(go_val)}")

    return diffs


def run_comprehensive_audit():
    print("=" * 80)
    print("GEMINI CHEF COMPREHENSIVE API AUDIT: PYTHON vs GO")
    print(f"Target 1 (Python / FastAPI): {PYTHON_BASE}")
    print(f"Target 2 (Go / Chi):         {GO_BASE}")
    print("=" * 80)

    # 1. Discover a sample recipe from Python
    status, _, recipes_list = fetch(f"{PYTHON_BASE}/api/recipes?limit=1")
    sample_recipe_id = "classic-pizzoccheri-della-valtellina"
    sample_image = None
    if status == 200 and isinstance(recipes_list, list) and len(recipes_list) > 0:
        sample_recipe_id = recipes_list[0].get("id", sample_recipe_id)
        sample_image = recipes_list[0].get("image_filename")

    test_cases = [
        # Health & System
        {"category": "Health", "name": "Health check", "path": "/api/health", "method": "GET"},

        # Recipes Read Queries
        {"category": "Recipes", "name": "List recipes (default)", "path": "/api/recipes", "method": "GET"},
        {"category": "Recipes", "name": "List recipes (limit=2, offset=0)", "path": "/api/recipes?limit=2&offset=0", "method": "GET"},
        {"category": "Recipes", "name": "List recipes (search q=curry)", "path": "/api/recipes?q=curry", "method": "GET"},
        {"category": "Recipes", "name": "List recipes (favorites=true)", "path": "/api/recipes?favorites=true", "method": "GET"},
        {"category": "Recipes", "name": "List recipes (category=Mains)", "path": "/api/recipes?category=Mains", "method": "GET"},
        {"category": "Recipes", "name": "List recipes (sort=name)", "path": "/api/recipes?sort=name&limit=2", "method": "GET"},
        {"category": "Recipes", "name": "List categories", "path": "/api/recipes/categories", "method": "GET"},
        {"category": "Recipes", "name": "List tags", "path": "/api/recipes/tags", "method": "GET"},
        {"category": "Recipes", "name": "Get single recipe", "path": f"/api/recipes/{sample_recipe_id}", "method": "GET"},
        {"category": "Recipes", "name": "Get recipe 404", "path": "/api/recipes/non-existent-recipe-xyz-123", "method": "GET"},
        {"category": "Recipes", "name": "Export recipes zip", "path": "/api/recipes/export/zip", "method": "GET"},

        # Meal Planner Read Queries
        {"category": "Planner", "name": "Get meal plan (default week)", "path": "/api/plan", "method": "GET"},
        {"category": "Planner", "name": "Get meal plan (start_date & end_date)", "path": "/api/plan?start_date=2026-11-09&end_date=2026-11-15", "method": "GET"},

        # Groceries Read Queries
        {"category": "Groceries", "name": "Get groceries list", "path": "/api/groceries", "method": "GET"},

        # Static Assets & SPA Routes
        {"category": "Static/SPA", "name": "SPA route /planner", "path": "/planner", "method": "GET"},
        {"category": "Static/SPA", "name": "SPA route /groceries", "path": "/groceries", "method": "GET"},
        {"category": "Static/SPA", "name": "SPA route /chat", "path": "/chat", "method": "GET"},
        {"category": "Static/SPA", "name": "SPA recipe route", "path": f"/recipes/{sample_recipe_id}", "method": "GET"},
        {"category": "Static/SPA", "name": "Static app.js", "path": "/app.js", "method": "GET"},
        {"category": "Static/SPA", "name": "Static manifest.json", "path": "/manifest.json", "method": "GET"},

        # Error Handling / Validation Tests (Malformed payloads)
        {"category": "Error Handling", "name": "POST /api/recipes with invalid JSON body", "path": "/api/recipes", "method": "POST", "body": b"{invalid_json", "headers": {"Content-Type": "application/json"}},
        {"category": "Error Handling", "name": "POST /api/plan with empty body", "path": "/api/plan", "method": "POST", "body": b"{}", "headers": {"Content-Type": "application/json"}},
        {"category": "Error Handling", "name": "POST /api/groceries with empty body", "path": "/api/groceries", "method": "POST", "body": b"{}", "headers": {"Content-Type": "application/json"}},
        {"category": "Error Handling", "name": "POST /api/chat with empty body", "path": "/api/chat", "method": "POST", "body": b"{}", "headers": {"Content-Type": "application/json"}},
    ]

    if sample_image:
        test_cases.append({"category": "Static/Images", "name": "Serve image (GET)", "path": f"/images/{sample_image}", "method": "GET"})
        test_cases.append({"category": "Static/Images", "name": "Serve image (HEAD)", "path": f"/images/{sample_image}", "method": "HEAD"})
    test_cases.append({"category": "Static/Images", "name": "Missing image 404 (GET)", "path": "/images/missing-image-not-found.jpg", "method": "GET"})

    results = []

    for tc in test_cases:
        path = tc["path"]
        method = tc["method"]
        body = tc.get("body")
        headers = tc.get("headers", {})
        py_url = f"{PYTHON_BASE}{path}"
        go_url = f"{GO_BASE}{path}"

        py_status, py_hdrs, py_data = fetch(py_url, method=method, headers=headers, body=body)
        go_status, go_hdrs, go_data = fetch(go_url, method=method, headers=headers, body=body)

        status_match = py_status == go_status
        py_ct = get_header(py_hdrs, "Content-Type").split(";")[0].strip()
        go_ct = get_header(go_hdrs, "Content-Type").split(";")[0].strip()
        ct_match = py_ct == go_ct or ("image" in py_ct and "image" in go_ct)

        diffs = []
        if not status_match:
            diffs.append(f"HTTP Status mismatch: Python={py_status}, Go={go_status}")
        if not ct_match and py_status == 200:
            diffs.append(f"Content-Type mismatch: Python='{py_ct}', Go='{go_ct}'")

        if isinstance(py_data, (dict, list)) and isinstance(go_data, (dict, list)):
            schema_diffs = compare_schemas(py_data, go_data)
            diffs.extend(schema_diffs)
        elif type(py_data) != type(go_data):
            diffs.append(f"Body type mismatch: Python={type(py_data).__name__}, Go={type(go_data).__name__}")

        results.append({
            "category": tc["category"],
            "test": tc["name"],
            "path": path,
            "method": method,
            "py_status": py_status,
            "go_status": go_status,
            "status_match": status_match,
            "diffs": diffs,
            "passed": len(diffs) == 0,
            "py_sample": str(py_data)[:100] if isinstance(py_data, str) else type(py_data).__name__,
            "go_sample": str(go_data)[:100] if isinstance(go_data, str) else type(go_data).__name__,
        })

    # Test SSE /api/events headers
    print("Testing /api/events SSE handshake...")
    try:
        req_py = urllib.request.Request(f"{PYTHON_BASE}/api/events", headers={"Accept": "text/event-stream"})
        py_sse_ct = ""
        with urllib.request.urlopen(req_py, timeout=2) as resp:
            py_sse_ct = get_header(dict(resp.headers), "Content-Type")
    except Exception as e:
        py_sse_ct = f"err: {e}"

    try:
        req_go = urllib.request.Request(f"{GO_BASE}/api/events", headers={"Accept": "text/event-stream"})
        go_sse_ct = ""
        with urllib.request.urlopen(req_go, timeout=2) as resp:
            go_sse_ct = get_header(dict(resp.headers), "Content-Type")
    except Exception as e:
        go_sse_ct = f"err: {e}"

    results.append({
        "category": "SSE",
        "test": "Server-Sent Events Handshake",
        "path": "/api/events",
        "method": "GET",
        "py_status": 200 if "event-stream" in py_sse_ct else 0,
        "go_status": 200 if "event-stream" in go_sse_ct else 0,
        "status_match": ("event-stream" in py_sse_ct) == ("event-stream" in go_sse_ct),
        "diffs": [] if ("event-stream" in py_sse_ct and "event-stream" in go_sse_ct) else [f"SSE Content-Type mismatch: Python={py_sse_ct}, Go={go_sse_ct}"],
        "passed": "event-stream" in py_sse_ct and "event-stream" in go_sse_ct,
        "py_sample": py_sse_ct,
        "go_sample": go_sse_ct,
    })

    # Summary
    passed_count = sum(1 for r in results if r["passed"])
    print(f"\nAudit complete: {passed_count}/{len(results)} tests matched perfectly.\n")

    current_cat = None
    for r in results:
        if r["category"] != current_cat:
            current_cat = r["category"]
            print(f"\n--- {current_cat} ---")
        symbol = "✅" if r["passed"] else "⚠️ "
        print(f"{symbol} [{r['method']}] {r['path']} (Python {r['py_status']} vs Go {r['go_status']})")
        if r["diffs"]:
            for d in r["diffs"]:
                print(f"     • {d}")

    # Write report
    with open("scripts/audit_results.json", "w") as f:
        json.dump(results, f, indent=2)

    print("\nDetailed results saved to scripts/audit_results.json")


if __name__ == "__main__":
    run_comprehensive_audit()
