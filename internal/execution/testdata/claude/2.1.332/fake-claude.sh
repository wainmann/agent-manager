# Replays frames captured from Claude Code 2.1.332: an empty composer, a
# paste collapsed into a placeholder, and that placeholder with the caret at
# the start of the composer, where an Enter that did not submit it leaves it.
# Ctrl+C clears the composer.
# usage: sh fake-claude.sh FRAMES LAYOUT SUBMIT
# SUBMIT is the Enter after a paste that submits it, 0 for none.
frames=$1 layout=$2 submit=$3
row=$(grep -n '❯' "$frames/$layout-empty.txt" | tail -n 1 | cut -d: -f1)
show() {
	printf '\033[2J\033[H'
	awk 'NR > 1 { printf "\r\n" } { printf "%s", $0 }' "$frames/$layout-$1.txt"
	printf '\033[%d;%dH' "$row" "$2"
}
stty raw -echo
printf '\033[?2004h'
show empty 3
pasted=0 pressed=0
while :; do
	keys=$(dd bs=65536 count=1 2>/dev/null | od -An -v -c | tr -d ' \n')
	case $keys in
	*201~*)
		pasted=1 pressed=0
		show pasted 28
		;;
	003)
		pasted=0
		show empty 3
		;;
	'\r')
		[ "$pasted" = 1 ] || continue
		pressed=$((pressed + 1))
		if [ "$pressed" = "$submit" ]; then
			pasted=0
			show empty 3
		else
			show pasted-caret-start 3
		fi
		;;
	esac
done
