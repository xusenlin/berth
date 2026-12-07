# Invoked through SSH with the validated task and unit contents in variables.
unit=berth-task-$id
mkdir -p "$store"
exec 9<"$store"
flock -x 9
tmp=$(mktemp -d "$store/.save.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

printf '%s\n' "$meta" >"$tmp/meta"
printf '%s\n' "$script" >"$tmp/script"
printf '%s\n' "$timer" >"$tmp/timer"
printf '%s\n' "$service" >"$tmp/service"
sh -n "$tmp/script"

old=false
if [ -f "$store/$id.json" ]; then
    old=true
    cp "$units/$unit.timer" "$tmp/old.timer"
    cp "$units/$unit.service" "$tmp/old.service"
    cp "$store/$id.sh" "$tmp/old.script"
elif [ -e "$units/$unit.timer" ] || [ -e "$units/$unit.service" ]; then
    echo '同名 systemd 单元已存在' >&2
    exit 1
fi

# Keep the previous schedule if installing or activating its replacement fails.
rollback() {
    if $old; then
        mv "$tmp/old.timer" "$units/$unit.timer"
        mv "$tmp/old.service" "$units/$unit.service"
        mv "$tmp/old.script" "$store/$id.sh"
        ctl daemon-reload && ctl restart "$unit.timer"
    else
        ctl disable --now "$unit.timer" 2>/dev/null || true
        rm -f "$units/$unit.timer" "$units/$unit.service" "$store/$id.sh"
        ctl daemon-reload
    fi
}
trap 'rollback; rm -rf -- "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
mv "$tmp/script" "$store/$id.sh"
mv "$tmp/service" "$units/$unit.service"
mv "$tmp/timer" "$units/$unit.timer"
ctl daemon-reload
ctl enable "$unit.timer"
ctl restart "$unit.timer"
mv "$tmp/meta" "$store/$id.json"
trap 'rm -rf -- "$tmp"' EXIT
