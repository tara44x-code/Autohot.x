#!/bin/sh
# Needs only Go 1.24+. Works from Windows (Git Bash), Linux or macOS.
set -e
export GOOS=windows CGO_ENABLED=0
GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o Autohot.x-64bit.exe .
GOARCH=386 go build -trimpath -ldflags "-H windowsgui -s -w" -o Autohot.x-32bit.exe .
