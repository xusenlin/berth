import { useState } from "react";
import { Channel } from "mygo-runtime";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock, Download, Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { BackupDirectoryInput } from "@/components/backup-directory-input";
import { Confirm } from "@/components/confirm";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { message, toastError } from "@/lib/errors";
import { bytes } from "@/lib/format";
import { keys } from "@/lib/queries";
import { Apps, Servers, type Artifact, type DownloadProgress, type Env, type Task } from "@/mygo";

const days: Record<string, string> = {
  daily: "每天",
  Mon: "每周一",
  Tue: "每周二",
  Wed: "每周三",
  Thu: "每周四",
  Fri: "每周五",
  Sat: "每周六",
  Sun: "每周日",
};

export function TasksPanel({ serverId, env }: { serverId: string; env: Env }) {
  const qc = useQueryClient();
  const [draft, setDraft] = useState<Task | null>(null);
  const queryKey = keys.tasks(serverId);
  const tasks = useQuery({ queryKey, queryFn: () => Servers.tasks(serverId), refetchInterval: 30000 });
  const remove = useMutation({
    mutationFn: (id: string) => Servers.deleteTask(serverId, id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey });
      toast.success("已删除定时任务");
    },
    onError: (err) => toastError(err),
  });
  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-4">
        <p className="text-muted-foreground text-sm">任务以 {env.user} 身份，按服务器当地时间执行。</p>
        <Button
          size="sm"
          onClick={() =>
            setDraft({
              id: Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
                byte.toString(16).padStart(2, "0"),
              ).join(""),
              name: "目录备份",
              day: "daily",
              time: "03:00",
              kind: "backup",
              source: `${env.home}/senlinApps`,
              script: "",
            })
          }
        >
          <Plus />
          新建任务
        </Button>
      </div>
      {tasks.isLoading && <p className="text-muted-foreground text-sm">正在读取定时任务…</p>}
      {tasks.isError && (
        <p role="alert" className="text-destructive selectable text-sm">
          {message(tasks.error)}
        </p>
      )}
      {tasks.data?.length === 0 && (
        <div className="text-muted-foreground flex items-center justify-center gap-2 rounded-xl border border-dashed py-12 text-sm">
          <CalendarClock className="size-4" />
          这台服务器还没有定时任务
        </div>
      )}
      {tasks.data?.map(({ task, active, next, last, result, latest }) => (
        <div key={task.id} className="surface flex items-start justify-between gap-3 p-4">
          <div className="min-w-0 space-y-1">
            <div className="flex items-center gap-2">
              <span className="truncate text-sm font-medium">{task.name}</span>
              <span className="text-muted-foreground shrink-0 text-xs">{active === "active" ? "已启用" : active}</span>
            </div>
            <p className="text-sm">
              {days[task.day]} {task.time} · {task.kind === "backup" ? "目录备份" : "Shell 脚本"}
            </p>
            {task.kind === "backup" && (
              <p className="text-muted-foreground selectable break-all text-xs">
                {task.source} → {task.backupDir}
              </p>
            )}
            {latest && <DownloadBackup serverId={serverId} taskId={task.id} artifact={latest} />}
            {next && <p className="text-muted-foreground text-xs">下次执行 {next}</p>}
            {last && (
              <p className={result === "success" ? "text-muted-foreground text-xs" : "text-destructive text-xs"}>
                上次结束 {last} · {result === "success" ? "成功" : result}
              </p>
            )}
          </div>
          <div className="flex shrink-0 gap-1">
            <Button size="icon" variant="ghost" title="编辑任务" onClick={() => setDraft(task)}>
              <Pencil />
            </Button>
            <Confirm
              trigger={
                <Button size="icon" variant="ghost" title="删除任务" disabled={remove.isPending}>
                  <Trash2 />
                </Button>
              }
              title={`删除「${task.name}」？`}
              description="删除后将停止后续调度。已经生成的备份会保留。"
              action="删除"
              destructive
              onConfirm={() => remove.mutate(task.id)}
            />
          </div>
        </div>
      ))}
      {draft && (
        <TaskEditor
          initial={draft}
          existing={!!tasks.data?.some(({ task }) => task.id === draft.id)}
          serverId={serverId}
          home={env.home}
          close={() => setDraft(null)}
        />
      )}
    </div>
  );
}

function DownloadBackup({ serverId, taskId, artifact }: { serverId: string; taskId: string; artifact: Artifact }) {
  const qc = useQueryClient();
  const [progress, setProgress] = useState<DownloadProgress | null>(null);
  const download = useMutation({
    mutationFn: () => {
      setProgress(null);
      return Servers.downloadLatestBackup(serverId, taskId, new Channel<DownloadProgress>(setProgress));
    },
    onSuccess: (file) => {
      if (file) toast.success("备份已下载", {
        description: file,
        action: { label: "显示文件", onClick: () => { void Apps.reveal(file).catch((e) => toastError(e)); } },
      });
    },
    onError: (e) => {
      toastError(e);
      qc.invalidateQueries({ queryKey: keys.tasks(serverId) });
    },
  });
  const transfer = download.isPending ? progress : null;
  const percent = transfer && transfer.total > 0 ? Math.floor(100 * transfer.written / transfer.total) : 0;
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" variant="outline" disabled={download.isPending} onClick={() => download.mutate()}>
          {download.isPending ? <Loader2 className="animate-spin" /> : <Download />}
          {download.isPending ? (transfer ? "正在下载…" : "准备下载…") : "下载最近备份"}
        </Button>
        <span className="text-muted-foreground truncate text-xs" title={transfer?.name ?? artifact.name}>
          {transfer?.name ?? artifact.name} · {bytes(transfer?.total ?? artifact.size)}
        </span>
      </div>
      {transfer && (
        <div className="max-w-sm space-y-1">
          <Progress value={percent} aria-label="备份下载进度" />
          <div className="text-muted-foreground flex justify-between gap-3 text-xs tabular-nums">
            <span>已下载 {bytes(transfer.written)} / {bytes(transfer.total)}</span>
            <span>{percent}%</span>
          </div>
        </div>
      )}
    </div>
  );
}

function TaskEditor({
  initial,
  existing,
  serverId,
  home,
  close,
}: {
  initial: Task;
  existing: boolean;
  serverId: string;
  home: string;
  close: () => void;
}) {
  const qc = useQueryClient();
  const [task, setTask] = useState(initial);
  const directory = useQuery({
    queryKey: ["backup-directory-preview", home, task.name, task.id],
    queryFn: () => Servers.backupDirectory(home, task.name, task.id),
    enabled: task.kind === "backup" && !!task.name.trim(),
  });
  function update(key: keyof Task, value: string) {
    setTask((t) => ({ ...t, [key]: value }));
  }
  const save = useMutation({
    mutationFn: () =>
      Servers.saveTask(serverId, {
        ...task,
        name: task.name.trim(),
        script: task.kind === "script" ? task.script : "",
        source: task.kind === "backup" ? task.source : "",
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.tasks(serverId) });
      toast.success("已保存定时任务");
      close();
    },
  });
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) close();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{existing ? "编辑定时任务" : "新建定时任务"}</DialogTitle>
          <DialogDescription>由服务器上的 systemd 调度。</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!save.isPending) save.mutate();
          }}
        >
          <div className="space-y-2">
            <Label htmlFor="task-name">任务名称</Label>
            <Input
              id="task-name"
              value={task.name}
              required
              maxLength={80}
              onChange={(e) => update("name", e.target.value)}
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-2">
              <Label htmlFor="task-day">重复</Label>
              <Select value={task.day} onValueChange={(v) => update("day", v)}>
                <SelectTrigger id="task-day" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(days).map(([v, label]) => (
                    <SelectItem key={v} value={v}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-2">
              <Label htmlFor="task-time">执行时间（服务器时间）</Label>
              <Input
                id="task-time"
                type="time"
                required
                value={task.time}
                onChange={(e) => update("time", e.target.value)}
              />
            </div>
          </div>
          <div className="space-y-2">
            <Label htmlFor="task-kind">任务类型</Label>
            <Select value={task.kind} onValueChange={(v) => update("kind", v)}>
              <SelectTrigger id="task-kind" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="backup">目录备份</SelectItem>
                <SelectItem value="script">Shell 脚本</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {task.kind === "backup" ? (
            <div className="space-y-2">
              <Label htmlFor="task-source">要备份的目录</Label>
              <BackupDirectoryInput serverId={serverId} home={home} value={task.source} onChange={(path) => update("source", path)} />
              {directory.data && (
                <p className="text-muted-foreground selectable break-all text-xs">
                  保存到 {directory.data}。备份成功后清理该目录中超过 7 天的归档。
                </p>
              )}
              {initial.backupDir && directory.data && directory.data !== initial.backupDir && (
                <p className="text-muted-foreground selectable break-all text-xs">已有归档保留在 {initial.backupDir}。</p>
              )}
              <p className="text-muted-foreground text-xs">
                按文件打包。运行中的数据库可用 Shell 脚本调用数据库的备份工具。
              </p>
            </div>
          ) : (
            <div className="space-y-2">
              <Label htmlFor="task-script">脚本内容（/bin/sh）</Label>
              <Textarea
                id="task-script"
                required
                className="min-h-28 font-mono"
                placeholder="/bin/sh /opt/scripts/backup.sh"
                value={task.script}
                onChange={(e) => update("script", e.target.value)}
              />
              <p className="text-muted-foreground text-xs">
                将备份文件写入 <code>"$BERTH_BACKUP_DIR"</code>。脚本成功退出后，任务列表可下载最近的文件。
              </p>
            </div>
          )}
          {save.isError && (
            <p role="alert" className="text-destructive selectable text-sm">
              {message(save.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={save.isPending} onClick={close}>
              取消
            </Button>
            <Button disabled={save.isPending}>{save.isPending ? "正在保存…" : "保存任务"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
