#!/bin/sh
# Usage: .dev/stats.sh <platform> [days]  — see .dev/stats/main.go.
host-exec "[Console]::OutputEncoding=[Text.Encoding]::UTF8; \$env:Path=\"\$env:LOCALAPPDATA\\Programs\\go\\bin;\$env:Path\"; Set-Location -LiteralPath 'D:\\AI\\claude-docker\\workspace\\publisher'; go run ./.dev/stats '$1' '${2:-35}' 2>&1 | Out-String -Width 400" 2>&1 | grep -v -e CLIXML -e '<Objs' -e '^<Obj'
