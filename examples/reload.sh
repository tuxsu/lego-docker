#!/bin/sh
set -eu
/app/server --check-config
kill -HUP 1
