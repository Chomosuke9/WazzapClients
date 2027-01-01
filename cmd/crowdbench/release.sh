#!/bin/sh
# Keeps a release's results where the website reads them, the repository's
# branch "benchmarks", a file for each release: run by
# .github/workflows/benchmark.yml once a release is measured.
#
#	release.sh <tag> <the release before, or ""> <when it came out> <folder of results> <git remote>
#
# The folder has what the workflow's two jobs uploaded, as
# benchmark-background/benchmark.json and benchmark-window/benchmark.json.
set -eu
tag=$1 previous=$2 date=$3 results=$4 remote=$5
case $tag in
v[0-9]*) ;;
*) echo "release.sh: $tag isn't a release" >&2; exit 1 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
jq -n --tab --arg tag "$tag" --arg previous "$previous" --arg date "$date" \
	--slurpfile background "$results/benchmark-background/benchmark.json" \
	--slurpfile window "$results/benchmark-window/benchmark.json" \
	'{tag: $tag, previous: $previous, date: $date, background: $background[0], window: $window[0]}' > "$tmp/release.json"

# Two releases can be measured at once: the one that comes second starts over
# from what the first pushed.
for try in 1 2 3 4 5; do
	rm -rf "$tmp/branch"
	found=0
	git ls-remote --exit-code --heads "$remote" benchmarks > /dev/null || found=$?
	case $found in
	0) git clone -q --depth 1 --branch benchmarks "$remote" "$tmp/branch" ;;
	2) # the first release measured
		git init -q -b benchmarks "$tmp/branch"
		git -C "$tmp/branch" remote add origin "$remote"
		cat > "$tmp/branch/README.md" <<-'EOF'
		# Benchmarks

		What each release of WazzapClients costs in a busy account, as measured by `cmd/crowdbench` on
		GitHub's machines (`.github/workflows/benchmark.yml` on `main`). The website shows these files.
		EOF
		;;
	*) exit "$found" ;;
	esac
	cp "$tmp/release.json" "$tmp/branch/$tag.json"
	git -C "$tmp/branch" add README.md "$tag.json"
	if git -C "$tmp/branch" diff --cached --quiet; then
		echo "$tag is there already"
		exit
	fi
	git -C "$tmp/branch" -c user.name='github-actions[bot]' -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
		commit -q -m "Benchmark of $tag"
	if LC_ALL=C git -C "$tmp/branch" push -q origin benchmarks 2> "$tmp/said"; then
		echo "kept the results of $tag"
		exit
	fi
	cat "$tmp/said" >&2
	# "fetch first" and "non-fast-forward": someone pushed meanwhile. "reference
	# already exists" and "cannot lock ref": at the very same time.
	grep -qE 'fetch first|non-fast-forward|already exists|cannot lock ref' "$tmp/said" || exit 1
	echo "someone pushed meanwhile (try $try)"
	sleep "$try"
done
exit 1
