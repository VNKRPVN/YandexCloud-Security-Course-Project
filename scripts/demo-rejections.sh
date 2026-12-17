#!/bin/sh
set -eu
exec sh "$(dirname "$0")/demo.sh" --case rejections "$@"
