# Re-parses each AW's front matter with a YAML parser (read-only gh api) and updates inventory.json in place.
import json, subprocess, sys, yaml, re
with open(sys.argv[1]) as f:
    inv = json.load(f)
with open("refresh/outputs.txt") as f:
    OUT = set(f.read().split())
def src(repo, id):
    try:
        r = subprocess.run(["gh", "api", f"repos/{repo}/contents/.github/workflows/{id}.md", "-H", "Accept: application/vnd.github.raw"], capture_output=True, text=True, check=True)
    except (subprocess.CalledProcessError, OSError) as e:
        detail = e.stderr.strip() if isinstance(e, subprocess.CalledProcessError) and e.stderr else str(e)
        raise RuntimeError(f"Failed to retrieve workflow source for {repo}/{id}: {detail}") from e
    return r.stdout
for r in inv["repos"]:
    for a in r["aws"]:
        s = src(r["repo"], a["id"])
        m = re.match(r"^---\n(.*?)\n---", s, re.S)
        a["hasSource"] = bool(m)
        if not m: continue
        try: y = yaml.safe_load(m.group(1)) or {}
        except Exception as e: a["parseError"] = str(e)[:80]; continue
        on = y.get("on", y.get(True, {}))
        on = on if isinstance(on, dict) else {str(on): None}
        k = set()
        for t in on:
            t = str(t)
            if t in ("schedule",): k.add("schedule")
            if t in ("slash_command", "command"): k.add("command")
            if t in ("issues", "issue_comment"): k.add("issue")
            if t.startswith("pull_request"): k.add("pr")
            if t in ("workflow_run", "check_run", "check_suite"): k.add("ci")
            if t == "label_command": k.add("label")
            if t == "workflow_dispatch": k.add("manual")
        if isinstance(on.get("issues"), dict) and "labeled" in str(on["issues"]): k.add("label")
        if isinstance(on.get("pull_request"), dict) and "labeled" in str(on["pull_request"]): k.add("label")
        a["triggers"] = sorted(k)
        e = y.get("engine", "copilot")
        a["engine"] = e.get("id", "copilot") if isinstance(e, dict) else str(e)
        so = y.get("safe-outputs") or {}
        a["safe"] = [x for x in so if x in OUT]
        a["name"] = y.get("name", a["id"])
        a["description"] = (y.get("description") or "").strip().split("\n")[0][:200]
        a["network"] = y.get("network") if isinstance(y.get("network"), str) else ("custom" if y.get("network") else "defaults")
with open(sys.argv[1], "w") as f:
    json.dump(inv, f, indent=1)
