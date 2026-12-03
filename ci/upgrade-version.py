#!/usr/bin/env python3
"""Upgrade the cwmerch deployments to the version just delivered.

For each project of ci/upgrades/<branch>.json (the branch the pipeline runs
on, CI_COMMIT_BRANCH), after the build:
  * clones the infrastructure repository;
  * sets the API and UI image tags (one script for both, unlike cwcloud's
    api/ui pair) in its yaml file: cwmerch_api_image_tag and
    cwmerch_ui_image_tag (or the project's "api_key" / "ui_key"), and keeps
    cwmerch_version in step when the file has it (the role's single tag);
  * adds the Flyway migrations it doesn't have yet under the project's
    "migration_path": cwmerch-db/mysql to <migration_path>/migrations and
    cwmerch-db/postgresql to <migration_path>/migrations-postgresql, the two
    folders the cwmerch role picks from by cwmerch_db_type (a released
    migration is never overwritten: Flyway checksums it);
  * commits and pushes.

Environment:
  VERSION         the delivered version (ci/compute-env.sh)
  CI_COMMIT_BRANCH  picks ci/upgrades/<branch>.json (main when unset)
  UPGRADE_CONFIG  overrides it: a config name under ci/upgrades or a .json path
  <cred>          each project's credentials ("user:token"), named by its "cred"
  DRY_RUN         when set, nothing is pushed (the change is shown instead)
  WORK_DIR        where the repositories are cloned (default: /root/cwmerch)

Project fields: git (with $$CREDS), cred, name (clone directory, unique),
yaml_path, migration_path (the role's templates folder), and optionally api_key,
ui_key, version_key.
"""

import json
import os
import re
import shutil
import subprocess
import sys

VERSION = os.getenv("VERSION", "").strip()
# The config is named after the branch (ci/upgrades/<branch>.json), as in cwcloud.
CONFIG = os.getenv("UPGRADE_CONFIG") or os.getenv("CI_COMMIT_BRANCH") or "main"
DRY_RUN = os.getenv("DRY_RUN", "").lower() not in ("", "0", "false", "no")
WORK_DIR = os.getenv("WORK_DIR", "/root/cwmerch")

# source folder -> folder under the project's migration_path
MIGRATIONS = {
    "./cwmerch-db/mysql": "migrations",
    "./cwmerch-db/postgresql": "migrations-postgresql",
}
# Versioned / repeatable Flyway migrations only (not init-existing-instance.sql,
# which is run by hand on an existing WordPress).
FLYWAY_FILE = re.compile(r"^[VR]\d*(_\d+)*__.+\.sql$")
DEFAULT_KEYS = {
    "api_key": "cwmerch_api_image_tag",
    "ui_key": "cwmerch_ui_image_tag",
    "version_key": "cwmerch_version",
}


def fail(msg):
    print(f"upgrade-version: {msg}", file=sys.stderr)
    sys.exit(1)


def redact(text, secret):
    return text.replace(secret, "***") if secret else text


def run(args, cwd=None, secret=None, check=True):
    print("+ " + redact(" ".join(args), secret))
    # Python 3.6 on the runner: no capture_output / text.
    res = subprocess.run(args, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True)
    out = redact((res.stdout or "") + (res.stderr or ""), secret).strip()
    if out:
        print(out)
    if check and res.returncode != 0:
        fail(f"command failed ({res.returncode}): {redact(' '.join(args), secret)}")
    return res


def set_keys(file_path, tags, optional):
    """Sets key: "value" lines in a yaml file: the tags (added at the end when
    missing) and the optional keys (only when present)."""
    with open(file_path, "r") as f:
        lines = f.read().splitlines()
    found = set()
    for i, line in enumerate(lines):
        for key, value in {**tags, **optional}.items():
            if re.match(rf"^{re.escape(key)}\s*:", line):
                comment = ""
                m = re.search(r"\s+#.*$", line)
                if m:
                    comment = m.group(0)
                lines[i] = f'{key}: "{value}"{comment}'
                found.add(key)
    for key, value in tags.items():
        if key not in found:
            lines.append(f'{key}: "{value}"')
    with open(file_path, "w") as f:
        f.write("\n".join(lines) + "\n")


def add_missing_migrations(migration_path):
    added = []
    for source, folder in MIGRATIONS.items():
        dest_dir = os.path.join(migration_path, folder)
        os.makedirs(dest_dir, exist_ok=True)
        for sql in sorted(os.listdir(source)):
            src = os.path.join(source, sql)
            dest = os.path.join(dest_dir, sql)
            if os.path.isfile(src) and FLYWAY_FILE.match(sql) and not os.path.exists(dest):
                shutil.copy2(src, dest)
                added.append(f"{folder}/{sql}")
    return added


def upgrade(project):
    name = project["name"]
    cred = os.getenv(project.get("cred", ""), "")
    if "$$CREDS" in project["git"] and not cred:
        fail(f"{name}: the {project.get('cred')} variable is not set")
    url = project["git"].replace("$$CREDS", cred)
    repo_dir = os.path.join(WORK_DIR, name)
    keys = {k: project.get(k, v) for k, v in DEFAULT_KEYS.items()}

    print(f"== {name} -> {VERSION}")
    shutil.rmtree(repo_dir, ignore_errors=True)
    os.makedirs(os.path.dirname(repo_dir), exist_ok=True)
    run(["git", "clone", "--depth", "1", url, repo_dir], secret=cred)

    set_keys(
        os.path.join(repo_dir, project["yaml_path"]),
        {keys["api_key"]: VERSION, keys["ui_key"]: VERSION},
        {keys["version_key"]: VERSION},
    )
    added = add_missing_migrations(os.path.join(repo_dir, project["migration_path"]))
    if added:
        print(f"{name}: new migrations {', '.join(added)}")

    run(["git", "add", "-A"], cwd=repo_dir)
    if run(["git", "diff", "--cached", "--quiet"], cwd=repo_dir, check=False).returncode == 0:
        print(f"{name}: already up to date")
        return
    run(["git", "-c", "user.name=cwmerch-ci", "-c", "user.email=cwmerch-ci@noreply.cwcloud.tech", "-c", "commit.gpgsign=false",
         "commit", "-m", f"Update cwmerch {VERSION}"], cwd=repo_dir)
    if DRY_RUN:
        run(["git", "show", "--stat", "HEAD"], cwd=repo_dir)
        print(f"{name}: DRY_RUN, not pushed")
        return
    run(["git", "push", url, "HEAD"], cwd=repo_dir, secret=cred)


def main():
    if not re.match(r"^\d+(\.\d+)*$", VERSION):
        fail(f"VERSION must be a version number, got {VERSION!r}")
    path = CONFIG if CONFIG.endswith(".json") else f"./ci/upgrades/{CONFIG}.json"
    if not os.path.isfile(path):
        print(f"upgrade-version: no {path}, nothing to upgrade for this branch")
        return
    with open(path, "r") as f:
        projects = json.load(f)
    for p in projects:
        if not p.get("migration_path"):
            fail(f"{p.get('name')}: migration_path is required (sql_path / sql_type are gone)")
    names = [p["name"] for p in projects]
    if len(names) != len(set(names)):
        fail("each project needs a unique name (it is its clone directory)")
    for project in projects:
        upgrade(project)


if __name__ == "__main__":
    main()
