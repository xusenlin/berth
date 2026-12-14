import { Boxes, GripVertical, Plus } from "lucide-react";
import { SortableList, useListOrder, useSortableRow } from "@/components/sortable-list";
import { AppState } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { message } from "@/lib/errors";
import { bytes, duration, release } from "@/lib/format";
import { useNav } from "@/lib/nav";
import type { useApps } from "@/lib/queries";
import { cn } from "@/lib/utils";
import type { Info } from "@/mygo";

export function AppsTable({ serverId, apps, onCreate }: { serverId: string; apps: ReturnType<typeof useApps>; onCreate: () => void }) {
  const { rows, saveOrder } = useListOrder(`berth.appOrder.${serverId}`, apps.data ?? [], (row) => row.app.name);
  if (apps.isError) {
    return <p className="text-destructive selectable text-sm">{message(apps.error)}</p>;
  }
  if (!apps.data) {
    return (
      <div className="space-y-2">
        {Array.from({ length: 3 }, (_, i) => (
          <Skeleton key={i} className="h-9 w-full" />
        ))}
      </div>
    );
  }
  if (apps.data.length === 0) {
    return (
      <div className="text-muted-foreground flex flex-col items-center gap-3 rounded-xl border border-dashed py-14 text-sm">
        <span className="bg-primary/10 text-primary flex size-11 items-center justify-center rounded-full">
          <Boxes className="size-5" />
        </span>
        这台服务器上还没有应用
        <Button size="sm" variant="outline" onClick={onCreate}>
          <Plus />
          新建应用
        </Button>
      </div>
    );
  }
  return (
    <div className="surface overflow-hidden">
      <SortableList ids={rows.map((row) => row.app.name)} onReorder={saveOrder}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-8 pr-0 first:pl-2"><span className="sr-only">排序</span></TableHead>
              <TableHead>应用</TableHead>
              <TableHead>端口</TableHead>
              <TableHead>版本</TableHead>
              <TableHead>状态</TableHead>
              <TableHead className="text-right">内存</TableHead>
              <TableHead className="text-right">运行时长</TableHead>
              <TableHead className="text-right">自启</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <AppRow key={row.app.name} serverId={serverId} info={row} canSort={rows.length > 1} />
            ))}
          </TableBody>
        </Table>
      </SortableList>
    </div>
  );
}

function AppRow({ serverId, info, canSort }: { serverId: string; info: Info; canSort: boolean }) {
  const { app, status, current, error } = info;
  const { go } = useNav();
  const { ref, style, activator, isDragging } = useSortableRow(app.name, canSort);
  return (
    <TableRow
      ref={ref}
      style={style}
      className={cn("group cursor-pointer", isDragging && "bg-card relative z-10 shadow-md")}
      onClick={() => go({ server: serverId, app: app.name })}
    >
      <TableCell className="w-8 pr-0 first:pl-2">
        {activator && (
          <button
            type="button"
            {...activator}
            aria-label={`调整 ${app.name} 的顺序`}
            title="拖动排序，或按空格后用上下方向键移动"
            onClick={(event) => event.stopPropagation()}
            className="text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:ring-ring flex size-6 shrink-0 touch-none cursor-grab items-center justify-center rounded active:cursor-grabbing focus-visible:ring-2"
          >
            <GripVertical className="size-4" />
          </button>
        )}
      </TableCell>
      <TableCell className="max-w-72">
        <div className="group-hover:text-primary font-medium transition-colors">
          {app.name}
          {error && <span className="text-destructive ml-2 text-xs font-normal">{error}</span>}
        </div>
        {app.note && (
          <div className="text-muted-foreground truncate text-xs" title={app.note}>
            {app.note.split("\n")[0]}
          </div>
        )}
      </TableCell>
      <TableCell className="font-mono">{app.preset === "caddy" ? "80, 443" : app.port || "-"}</TableCell>
      <TableCell className="font-mono text-xs">{release(current)}</TableCell>
      <TableCell>
        <AppState status={status} current={current} />
        {status.restarts > 0 && <span className="text-warning ml-2 text-xs">重启 {status.restarts} 次</span>}
      </TableCell>
      <TableCell className="text-right tabular-nums">{status.active === "active" ? bytes(status.memory) : "-"}</TableCell>
      <TableCell className="text-right tabular-nums">{status.active === "active" ? duration(status.uptime) : "-"}</TableCell>
      <TableCell className="text-muted-foreground text-right">{status.enabled ? "开" : "关"}</TableCell>
    </TableRow>
  );
}
