#!/bin/sh
# Usage: .dev/netlog.sh <url> [seconds] [url filter]  — see .dev/netlog/main.go.
host-exec "[Console]::OutputEncoding=[Text.Encoding]::UTF8; \$env:Path=\"\$env:LOCALAPPDATA\\Programs\\go\\bin;\$env:Path\"; Set-Location -LiteralPath 'D:\\AI\\claude-docker\\workspace\\publisher'; go run ./.dev/netlog '$1' '${2:-12}' '$3' 2>&1 | Out-String -Width 1000" 2>&1 | grep -v -e CLIXML -e '<Objs' -e '^<Obj'
