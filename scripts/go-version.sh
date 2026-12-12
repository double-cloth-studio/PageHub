#!/usr/bin/env bash
set -Eeuo pipefail
module="$(dirname -- "${BASH_SOURCE[0]}")/../backend/go.mod"
toolchain="$(awk '$1 == "toolchain" {print $2}' "$module")"
if [[ ! "$toolchain" =~ ^go([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
  echo 'backend/go.mod 必须声明唯一、完整的 Go toolchain 版本' >&2
  exit 1
fi
printf '%s\n' "${BASH_REMATCH[1]}"
