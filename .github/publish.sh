#!/bin/sh
# Adds what's in a folder, the index and the plugins' files, to the branch
# "published". Files that are there stay: a list somebody still has names them.
set -eu
new=$(cd "$1" && pwd)
out=$(mktemp -d)/out
if git ls-remote --exit-code --heads origin published >/dev/null; then
	git fetch -q --depth=1 origin published
	git worktree add -q -B published "$out" FETCH_HEAD
else
	[ $? = 2 ] # there's no such branch yet, and not that GitHub didn't answer
	git worktree add -q --orphan -b published "$out"
fi
cp -R "$new/." "$out"
at=$(git rev-parse --short HEAD)
cd "$out"
git add -A
if git diff --cached --quiet; then
	echo "nothing new"
	exit
fi
git -c user.name="github-actions[bot]" -c user.email="41898282+github-actions[bot]@users.noreply.github.com" commit -qm "The plugins as of $at"
git push -q origin published
