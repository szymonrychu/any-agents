#!/bin/sh
# Rename the service: module path, name, CRD API group and env prefix, in every file.
#   scripts/rename.sh <module> <name> <api-group>
# The current values are read from go.mod and internal/brand/brand.go, so the
# script can run again after a rename.
set -eu

if [ "$#" -ne 3 ]; then
	echo "usage: $0 <module> <name> <api-group>" >&2
	exit 2
fi
new_module=$1
new_name=$2
new_group=$3

case $new_name in
	[a-z]*) ;;
	*) echo "name must start with a lower-case letter" >&2; exit 2 ;;
esac
case $new_name in
	*[!a-z0-9-]*) echo "name may only hold a-z, 0-9 and -" >&2; exit 2 ;;
esac
case $new_group in
	*.*) ;;
	*) echo "api-group must be a DNS name with a dot" >&2; exit 2 ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

brand=internal/brand/brand.go
old_module=$(sed -n 's/^module //p' go.mod)
old_name=$(sed -n 's/^[[:space:]]*Name = "\(.*\)"$/\1/p' "$brand")
old_group=$(sed -n 's/^[[:space:]]*APIGroup = "\(.*\)"$/\1/p' "$brand")
old_env=$(sed -n 's/^[[:space:]]*EnvPrefix = "\(.*\)"$/\1/p' "$brand")
new_env="$(printf '%s' "$new_name" | tr 'a-z-' 'A-Z_')_"

if [ -z "$old_module" ] || [ -z "$old_name" ] || [ -z "$old_group" ] || [ -z "$old_env" ]; then
	echo "cannot read the current identity from go.mod and $brand" >&2
	exit 1
fi

# One pass over every text file; the alternation is ordered longest first so the
# group and the module are rewritten before the bare name they contain.
export OLD_MODULE=$old_module OLD_NAME=$old_name OLD_GROUP=$old_group OLD_ENV=$old_env
export NEW_MODULE=$new_module NEW_NAME=$new_name NEW_GROUP=$new_group NEW_ENV=$new_env
# The files are the ones git tracks plus the untracked ones it does not ignore
# (so never .git, a file in a worktree, nor node_modules or dist). Without git
# every file but .git is taken.
list_files() {
	if git rev-parse --git-dir >/dev/null 2>&1; then
		git -c core.quotepath=off ls-files --cached --others --exclude-standard
	else
		find . -type f -not -path './.git/*' -not -name .git | sed 's#^\./##'
	fi
}
list_files | while IFS= read -r f; do
	[ -f "$f" ] && [ ! -L "$f" ] || continue
	case $f in *.sum) continue ;; esac
	grep -Iq . "$f" 2>/dev/null || continue
	perl -pi -e '
		BEGIN {
			%m = ($ENV{OLD_GROUP} => $ENV{NEW_GROUP}, $ENV{OLD_MODULE} => $ENV{NEW_MODULE},
			      $ENV{OLD_ENV} => $ENV{NEW_ENV}, $ENV{OLD_NAME} => $ENV{NEW_NAME});
			$re = join("|", map { quotemeta } sort { length($b) <=> length($a) } keys %m);
		}
		s/($re)/$m{$1}/g;
	' "$f"
done

if [ "$old_name" != "$new_name" ] && [ -d "cmd/$old_name" ]; then
	mv "cmd/$old_name" "cmd/$new_name"
fi
echo "renamed $old_name -> $new_name (module $new_module, group $new_group, env ${new_env}*)"
