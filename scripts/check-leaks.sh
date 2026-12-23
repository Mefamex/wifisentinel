#!/usr/bin/env bash
# check-leaks.sh - verify no committed personal paths, secrets, or build artifacts.
set -euo pipefail
export LC_ALL=C

REPO="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO"

fail=0

echo "==> tracked binary check"
if git ls-files -z 2>/dev/null | xargs -0 -I{} sh -c 'test -f "{}" && test -x "{}"' 2>/dev/null; then :; fi
if git ls-files | grep -E '(^wifisentinel$|\.exe$|\.dll$|\.so$|\.dylib$)'; then
	echo "ERROR: tracked binary artifact"
	fail=1
fi

echo "==> committed private files check"
if git log --all --name-only --format= 2>/dev/null | grep -E '\.local(\.|$)' | grep -v '\.example\.' | head -5; then
	if git log --all --name-only --format= 2>/dev/null | grep -E '\.local(\.|$)' | grep -v '\.example\.'; then
		echo "ERROR: private (*.local) file in history"
		fail=1
	fi
fi

echo "==> personal path check"
# Scan tracked and untracked non-ignored files for personal machine paths (skip gitignored *.local.*).
matches="$(git ls-files -z --cached --others --exclude-standard 2>/dev/null \
	| while IFS= read -r -d '' f; do
		[ -f "$f" ] || continue
		grep -nEH '/home/[a-z][a-z0-9_-]*|/mnt/[A-Za-z]|/Users/[a-z]|C:\\Users\\[A-Za-z]' "$f" 2>/dev/null || true
	done)"
if [ -n "$matches" ]; then
	printf '%s\n' "$matches" | head -20
	echo "ERROR: personal machine paths found"
	fail=1
fi

echo "==> repo hygiene (gitignored files still on disk are fine; tracked is not)"
for pat in plan.md config.yaml; do
	if git ls-files | grep -F "$pat"; then
		echo "ERROR: tracked $pat"
		fail=1
	fi
done
if git ls-files | grep -E '(^|/)\.env(\.|$)' | grep -vE '\.example\.'; then
	echo "ERROR: tracked .env"
	fail=1
fi

if [ "$fail" -eq 0 ]; then echo "OK: no leaks detected."; fi
exit "$fail"
