import { useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArchiveRestore, Cpu, HardDrive, Loader2, MemoryStick, MoreHorizontal, Pencil, Plus, Plug, RefreshCw, Server, Trash2, TriangleAlert, Unplug } from "lucide-react";
import { toast } from "sonner";
import { AppDialog } from "@/components/app-form";
import { AppsTable } from "@/components/apps-table";
import { Confirm } from "@/components/confirm";
import { Code } from "@/components/copy";
import { PageHeader } from "@/components/page-header";
import { DomainsPanel } from "@/components/domains-panel";
import { TasksPanel } from "@/components/tasks-panel";
import { PortsPanel } from "@/components/ports-panel";
import { RestoreDialog } from "@/components/restore-dialog";
import { ServerDialog } from "@/components/server-dialog";
import { ServerDot, serverLabels } from "@/components/status";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { message, toastError } from "@/lib/errors";
import { bytes, duration, percent } from "@/lib/format";
import { useNav } from "@/lib/nav";
import { keys, useApps, useOverview, usePorts, useServerLink } from "@/lib/queries";
import { cn } from "@/lib/utils";
import { Servers, type Env, type Overview } from "@/mygo";

export function ServerPage({ serverId }: { serverId: string }) {
  const qc = useQueryClient();
  const { go, route } = useNav();
  const { view, offline, conn, connecting, ready, env, connect, disconnect } = useServerLink(serverId);
  const overview = useOverview(serverId, ready);
  const apps = useApps(serverId, ready && !!env?.systemd);
  const ports = usePorts(serverId, ready);
  const [editing, setEditing] = useState(false);
  const [creating, setCreating] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [tab, setTab] = useState(route.tab ?? "apps");

  const del = useMutation({
    mutationFn: () => Servers.delete(serverId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.servers });
      go({});
      toast.success("已删除服务器，服务器上的应用不受影响");
    },
    onError: (e) => toastError(e),
  });

  if (!view) return null;
  const s = view.server;
  const status = connecting ? "connecting" : offline ? "disconnected" : conn.isError ? "error" : view.status;

  return (
    <>
      <PageHeader
        actions={
          <>
            <Button
              variant="ghost"
              size="icon"
              className="size-8"
              title="刷新"
              onClick={() => {
                if (!ready) return connect();
                qc.invalidateQueries({ queryKey: keys.overview(serverId) });
                qc.invalidateQueries({ queryKey: keys.apps(serverId) });
                qc.invalidateQueries({ queryKey: keys.ports(serverId) });
                qc.invalidateQueries({ queryKey: keys.tasks(serverId) });
                qc.invalidateQueries({ queryKey: keys.domains(serverId) });
              }}
            >
              <RefreshCw className={cn(connecting && "animate-spin")} />
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon" className="size-8">
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onClick={() => setEditing(true)}>
                  <Pencil />
                  编辑连接
                </DropdownMenuItem>
                {!offline && view.status === "connected" ? (
                  <DropdownMenuItem onClick={() => disconnect().then(() => toast.success(`已断开 ${s.name}`), toastError)}>
                    <Unplug />
                    断开连接
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem onClick={connect}>
                    <Plug />
                    连接
                  </DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
                <Confirm
                  trigger={
                    <DropdownMenuItem variant="destructive" onSelect={(e) => e.preventDefault()}>
                      <Trash2 />
                      删除服务器
                    </DropdownMenuItem>
                  }
                  title={`删除 ${s.name}？`}
                  description="只从 Berth 中移除这台服务器和保存的密码。服务器上的应用和定时任务会继续运行，重新添加后即可恢复管理。"
                  action="删除"
                  destructive
                  onConfirm={() => del.mutate()}
                />
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        }
      >
        <ServerDot status={status} />
        <span className="truncate font-semibold tracking-tight">{s.name}</span>
        <span className="text-muted-foreground truncate text-sm">
          {s.user}@{s.host}
          {s.port !== 22 && `:${s.port}`}
        </span>
        <span className="bg-muted text-muted-foreground shrink-0 rounded-full px-2 py-0.5 text-xs">{offline && !connecting ? "已断开" : serverLabels[status]}</span>
      </PageHeader>

      <div className="flex-1 overflow-y-auto">
        <div className="mx-auto w-full max-w-6xl space-y-6 p-6">
        {offline && !connecting && (
          <div className="text-muted-foreground flex flex-col items-center gap-3 rounded-xl border border-dashed py-14 text-sm">
            <span className="bg-muted flex size-11 items-center justify-center rounded-full">
              <Unplug className="size-5" />
            </span>
            已断开与 {s.name} 的连接，不会自动重连
            <Button size="sm" onClick={connect}>
              <Plug />
              连接
            </Button>
          </div>
        )}
        {!offline && conn.isError && (
          <Alert variant="destructive">
            <TriangleAlert />
            <AlertTitle>无法连接</AlertTitle>
            <AlertDescription>
              <p className="selectable break-all">{message(conn.error)}</p>
              <div className="mt-2 flex gap-2">
                <Button size="sm" variant="outline" onClick={connect}>
                  重试
                </Button>
                <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
                  编辑连接
                </Button>
              </div>
            </AlertDescription>
          </Alert>
        )}
        {!offline && conn.isLoading && (
          <div className="text-muted-foreground flex items-center gap-2 text-sm">
            <Loader2 className="size-4 animate-spin" />
            正在连接 {s.host}…
          </div>
        )}
        {env && <EnvBanners serverId={serverId} env={env} />}
        {ready && <OverviewCards serverId={serverId} data={overview.data} />}

        {ready && env?.systemd && (
          <Tabs value={tab} onValueChange={setTab}>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <TabsList>
                <TabsTrigger value="apps">应用 {apps.data && <span className="text-muted-foreground">{apps.data.length}</span>}</TabsTrigger>
                <TabsTrigger value="ports">
                  端口 {ports.data && <span className="text-muted-foreground">{ports.data.listeners.filter((l) => l.proto === "tcp").length}</span>}
                </TabsTrigger>
                <TabsTrigger value="domains">域名管理</TabsTrigger>
                <TabsTrigger value="tasks">定时任务</TabsTrigger>
              </TabsList>
              {tab === "apps" && (
                <div className="flex gap-2">
                  <Button size="sm" variant="outline" onClick={() => setRestoring(true)}>
                    <ArchiveRestore />
                    从备份恢复
                  </Button>
                  <Button size="sm" onClick={() => setCreating(true)}>
                    <Plus />
                    新建应用
                  </Button>
                </div>
              )}
            </div>
            <TabsContent value="apps" className="mt-4">
              <AppsTable serverId={serverId} apps={apps} onCreate={() => setCreating(true)} />
            </TabsContent>
            <TabsContent value="ports" className="mt-4">
              <PortsPanel serverId={serverId} ports={ports.data} />
            </TabsContent>
            <TabsContent value="domains" className="mt-4">
              <DomainsPanel serverId={serverId} apps={apps.data ?? []} />
            </TabsContent>
            <TabsContent value="tasks" className="mt-4">
              <TasksPanel serverId={serverId} env={env} />
            </TabsContent>
          </Tabs>
        )}
        </div>
      </div>
      <ServerDialog open={editing} onOpenChange={setEditing} edit={view} />
      <AppDialog serverId={serverId} open={creating} onOpenChange={setCreating} />
      <RestoreDialog serverId={serverId} open={restoring} onOpenChange={setRestoring} />
    </>
  );
}

function EnvBanners({ serverId, env }: { serverId: string; env: Env }) {
  const qc = useQueryClient();
  const [lingerError, setLingerError] = useState("");
  const linger = useMutation({
    mutationFn: () => Servers.enableLinger(serverId),
    onSuccess: () => {
      toast.success("已开启 linger，应用将随服务器开机启动");
      qc.invalidateQueries({ queryKey: keys.connect(serverId) });
    },
    onError: (e) => setLingerError(message(e)),
  });
  if (!env.systemd) {
    return (
      <Alert variant="destructive">
        <TriangleAlert />
        <AlertTitle>没有检测到 systemd</AlertTitle>
        <AlertDescription>Berth 依靠服务器自带的 systemd 运行应用，这台服务器上无法管理应用。</AlertDescription>
      </Alert>
    );
  }
  if (env.mode === "user" && !env.linger) {
    return (
      <Alert>
        <TriangleAlert className="text-warning!" />
        <AlertTitle>普通用户的后台任务需要开启 linger</AlertTitle>
        <AlertDescription>
          <p>
            以普通用户 {env.user} 登录时，开启 linger 后，应用和定时任务在退出登录后仍可运行，服务器重启后也会自动启动。
            {env.sudo === "" && " 该用户没有 sudo，需要管理员执行下面的命令。"}
          </p>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            {env.sudo !== "" && (
              <Button size="sm" variant="outline" disabled={linger.isPending} onClick={() => linger.mutate()}>
                {linger.isPending && <Loader2 className="animate-spin" />}
                开启 linger
              </Button>
            )}
            <Code>{`sudo loginctl enable-linger ${env.user}`}</Code>
          </div>
          {lingerError && <p className="text-destructive selectable mt-2 text-xs">{lingerError}</p>}
        </AlertDescription>
      </Alert>
    );
  }
  return null;
}

function Meter({ value, warnAt = 80 }: { value: number; warnAt?: number }) {
  return (
    <Progress
      value={value}
      className={cn("h-1.5", value >= 90 ? "[&>*]:bg-destructive" : value >= warnAt ? "[&>*]:bg-warning" : "")}
    />
  );
}

function Card({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <div className="surface min-w-0 p-4">
      <div className="text-muted-foreground mb-3 flex items-center gap-2 text-xs font-medium">
        <span className="bg-primary/10 text-primary flex size-6 shrink-0 items-center justify-center rounded-md [&>svg]:size-3.5">{icon}</span>
        <span className="truncate">{title}</span>
      </div>
      {children}
    </div>
  );
}

function OverviewCards({ serverId, data }: { serverId: string; data: Overview | undefined }) {
  const [usage, setUsage] = useState<number | null>(null);
  const [measuring, setMeasuring] = useState(false);
  if (!data) {
    return (
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} className="h-[124px] rounded-xl" />
        ))}
      </div>
    );
  }
  const disk = data.appsDisk ?? data.disks[0];
  const cpu = data.cpuPercent;
  const mem = percent(data.memUsed, data.memTotal);
  return (
    <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <Card icon={<Server />} title="系统">
        <div className="truncate text-sm font-medium" title={data.os}>
          {data.os || "Linux"}
        </div>
        <div className="text-muted-foreground mt-1 truncate text-xs" title={data.kernel}>
          {data.arch} · {data.kernel.replace(/^Linux /, "")}
        </div>
        <div className="text-muted-foreground mt-0.5 text-xs">已运行 {duration(data.uptime)}</div>
      </Card>
      <Card icon={<Cpu />} title={`CPU · ${data.cpus} 核`}>
        <div className="mb-2 text-xl font-semibold tracking-tight tabular-nums">{cpu.toFixed(0)}%</div>
        <Meter value={cpu} />
        <div className="text-muted-foreground mt-1.5 text-xs tabular-nums">负载 {data.load.map((l) => l.toFixed(2)).join(" ")}</div>
      </Card>
      <Card icon={<MemoryStick />} title="内存">
        <div className="mb-2 text-xl font-semibold tracking-tight tabular-nums">
          {bytes(data.memUsed)} <span className="text-muted-foreground text-sm font-normal">/ {bytes(data.memTotal)}</span>
        </div>
        <Meter value={mem} />
        <div className="text-muted-foreground mt-1.5 text-xs tabular-nums">
          交换 {data.swapTotal > 0 ? `${bytes(data.swapUsed)} / ${bytes(data.swapTotal)}` : "未启用"}
        </div>
      </Card>
      <Card icon={<HardDrive />} title={`磁盘 · ${disk?.mount ?? "/"}`}>
        {disk ? (
          <>
            <div className="mb-2 text-xl font-semibold tracking-tight tabular-nums">
              {bytes(disk.used)} <span className="text-muted-foreground text-sm font-normal">/ {bytes(disk.total)}</span>
            </div>
            <Meter value={percent(disk.used, disk.total)} />
          </>
        ) : (
          <div className="text-muted-foreground text-sm">-</div>
        )}
        <div className="text-muted-foreground mt-1.5 flex items-center gap-1 text-xs tabular-nums">
          senlinApps 占用 {usage == null ? "-" : bytes(usage)}
          <button
            className="hover:text-foreground ml-auto"
            title="统计 senlinApps 占用（目录大时较慢）"
            disabled={measuring}
            onClick={async () => {
              setMeasuring(true);
              try {
                setUsage(await Servers.appsDiskUsage(serverId));
              } catch (e) {
                toastError(e);
              } finally {
                setMeasuring(false);
              }
            }}
          >
            <RefreshCw className={cn("size-3", measuring && "animate-spin")} />
          </button>
        </div>
      </Card>
    </div>
  );
}
