#!/usr/bin/env bash
# Prints the app's versionName and versionCode for a san_vpn version:
#
#   android/version.sh v0.8.0        ->  0.8.0 80099
#   android/version.sh v0.8.0-rc2    ->  0.8.0-rc2 80002
#   android/version.sh v0.8.0-dev    ->  0.8.0-dev.202612180130 80098      (dev build toward 0.8.0)
#   android/version.sh               ->  0.7.0-dev.202612180130 70098      (dev build: last tag, 0.0.0 without git)
#
# versionCode = (major*10000 + minor*100 + patch) * 100 + n, where n is 99
# for a release, the rc number (1-97) for a prerelease, 98 for a dev build
# and 0 for any other suffix. So every release outranks its prereleases and
# dev builds, and Google Play always sees a higher code for a later
# release. Minor and patch must stay below 100.
set -euo pipefail

v=${1:-}
dev=0
if [[ "$v" == *-dev ]]; then
	# v0.8.0-dev: a dev build on the way to 0.8.0.
	dev=1
	v=${v%-dev}
elif [ -z "$v" ] || [[ "$v" == dev* ]]; then
	dev=1
	# The last tag. Inside the builder the repository is a submodule whose
	# git folder is not mounted, so this falls back to 0.0.0 there: pass
	# VERSION=v0.8.0-dev to name a dev build.
	v=$(git -C "$(dirname "$0")/.." describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || echo v0.0.0)
fi
v=${v#v}
core=${v%%-*}
suffix=""
[[ "$v" == *-* ]] && suffix=${v#*-}
IFS=. read -r major minor patch <<<"$core"
major=${major:-0} minor=${minor:-0} patch=${patch:-0}
for n in "$major" "$minor" "$patch"; do
	[[ "$n" =~ ^[0-9]+$ ]] || { echo "version.sh: not a version: $1" >&2; exit 2; }
done
if [ "$minor" -ge 100 ] || [ "$patch" -ge 100 ]; then
	echo "version.sh: minor and patch must be below 100 for the versionCode: $1" >&2
	exit 2
fi
base=$(( (10#$major * 10000 + 10#$minor * 100 + 10#$patch) * 100 ))
if [ "$dev" = 1 ]; then
	echo "$core-dev.$(date -u +%Y%m%d%H%M) $((base + 98))"
elif [ -z "$suffix" ]; then
	echo "$core $((base + 99))"
elif [[ "$suffix" =~ ^rc\.?([0-9]+)$ ]] && [ "${BASH_REMATCH[1]}" -ge 1 ] && [ "${BASH_REMATCH[1]}" -le 97 ]; then
	echo "$core-$suffix $((base + 10#${BASH_REMATCH[1]}))"
else
	echo "$core-$suffix $base"
fi
