#!/bin/sh
# Needs only Go 1.24+. Works from Windows (Git Bash), Linux or macOS.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o Autohot.x.exe .
