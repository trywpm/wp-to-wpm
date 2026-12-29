#!/bin/sh

set -e

echo "::group::version info"
echo "wpm version: $(wpm --version)"
echo "svn version: $(svn --version --quiet)"
echo "::endgroup::"

echo "::group::revalidate-closures"
# Permanent closures are re-checked on Sundays (UTC).
if [ "$(date -u +%u)" = "7" ]; then
	revalidate-wpm -permanent
else
	revalidate-wpm
fi
echo "::endgroup::"
