#!/usr/bin/env bash
# Upgrade the deployments (ci/upgrades/main.json) to the version just delivered:
# image tags (API + UI) and the missing migrations (mysql or postgresql).

source ./ci/compute-env.sh

python3 ./ci/upgrade-version.py
