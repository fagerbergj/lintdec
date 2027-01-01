#!/usr/bin/env bash
set -euo pipefail

# Runs the model server in the foreground so systemd tracks the process directly.
/usr/local/bin/llama-server --port 11436 &
