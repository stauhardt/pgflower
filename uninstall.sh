#!/usr/bin/env bash
set -euo pipefail
INSTALL_DIR="${PGFLOWER_INSTALL_DIR:-$HOME/.local/bin}"
rm -f "$INSTALL_DIR/pgflower"
echo "🗑  removed $INSTALL_DIR/pgflower"
