import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Channel } from "mygo-runtime";
import { ArrowUpRight, Copy, FileText, Globe, Loader2, LockKeyhole, Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Confirm } from "@/components/confirm";
import { Code } from "@/components/copy";
import { deployLabels } from "@/components/deploy-panel";
import { AppState } from "@/components/status";
import { applyEvent, Steps, type StepView } from "@/components/steps";
import { Button } from "@/components/ui/button";
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { message, toastError } from "@/lib/errors";
import { useNav } from "@/lib/nav";
import { keys } from "@/lib/queries";
import { Apps, Servers, type Binding, type Event, type Info } from "@/mygo";

interface Draft {
  revision: string;
  previous: string;
  value: Binding;
}

export function DomainsPanel({ serverId, apps }: { serverId: string; apps: Info[] }) {
  const qc = useQueryClient();
  const { go } = useNav();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [steps, setSteps] = useState<StepView[]>([]);
  const queryKey = keys.domains(serverId);
  const refresh = () => {
    for (const key of [queryKey, keys.apps(serverId), keys.app(serverId, "caddy"), keys.ports(serverId), keys.releases(serverId, "caddy")]) {
      qc.invalidateQueries({ queryKey: key });
    }
  };
  const install = useMutation({
    mutationFn: async (release: string) => {
      setSteps([]);
      const channel = new Channel<Event>((event) => setSteps((prev) => applyEvent(prev, event.step === "upload" ? event : { ...event, progress: undefined })));
      const result = await Servers.installCaddy(serverId, release, channel);
      if (!result.ok) throw new Error(result.error + (result.rolledBack ? "，已回滚" : ""));
    },
    onSuccess: () => toast.success("Caddy 已发布并通过健康检查"),
    onSettled: refresh,
  });
  const change = useMutation({
    mutationFn: ({ revision, previous, value }: Omit<Draft, "value"> & { value: Binding | null }) =>
      Servers.changeDomain(serverId, revision, previous, value),
    onSuccess: (_, { value }) => {
      setDraft(null);
      toast.success(value ? "已保存域名并热重载 Caddy" : "已解除域名绑定");
    },
    onSettled: refresh,
  });
  const query = useQuery({
    queryKey,
    queryFn: () => Servers.domains(serverId),
    refetchInterval: install.isPending || change.isPending ? false : 30000,
    retry: false,
  });
  const state = query.data;
  const releases = useQuery({
    queryKey: keys.releases(serverId, "caddy"),
    queryFn: () => Apps.releases(serverId, "caddy"),
    enabled: !!state?.release,
  });
  const source = releases.data?.find((r) => r.id === state?.release)?.source;
  const archive = /^caddy_([0-9.]+)(_ratelimit)?_linux_(amd64|arm64)\.tar\.gz$/.exec(source ?? "");
  const version = archive?.[1];
  const withRateLimit = !!archive?.[2];
  const caddy = apps.find(({ app }) => app.name === "caddy");
  const targets = apps.filter(({ app, error }) => !error && app.name !== "caddy" && app.port && ![80, 443].includes(app.port));
  const pending = install.isPending || change.isPending;
  const disabled = pending || !state?.running || query.isError;
  const openApp = (tab: string) => go({ server: serverId, app: "caddy", tab });
  const edit = (binding?: Binding) => {
    if (!state) return;
    change.reset();
    const target = targets.find(({ app }) => app.name === binding?.app)?.app;
    setDraft({
      revision: state.revision,
      previous: binding?.host ?? "",
      value: { host: binding?.host ?? "", app: target?.name ?? "", port: target?.port ?? 0, extraUpstreams: binding?.extraUpstreams },
    });
  };
  const problem = query.isError ? message(query.error) : state?.problem;
  const hint = "请先将域名解析到这台服务器的公网地址，并放行 TCP 80 和 443 端口。";

  return (
    <div className="space-y-4 text-sm">
      {query.isLoading && <p className="text-muted-foreground">正在检查 Caddy…</p>}
      {problem && (
        <div role="alert" className="surface flex items-center justify-between gap-4 p-4">
          <span className="text-destructive selectable break-all">{problem}</span>
          <div className="flex gap-1">
            {state?.release && <CaddyfileButton serverId={serverId} />}
            {caddy && <Button variant="outline" size="sm" onClick={() => openApp("overview")}>查看应用</Button>}
          </div>
        </div>
      )}
      {state && !problem && !state.release && !install.isPending && (
        <div className="surface flex flex-col items-center gap-3 px-5 py-10 text-center">
          <span className="bg-primary/10 text-primary flex size-11 items-center justify-center rounded-xl"><Globe className="size-5" /></span>
          <h3 className="text-base font-semibold">为应用绑定域名，自动启用 HTTPS</h3>
          <p className="text-muted-foreground max-w-md leading-6">
            Berth 将通过 SSH 安装内置的 Caddy v{state.bundled}（含限流模块），作为独立应用运行。绑定域名后，Caddy 会自动申请和续期证书。
          </p>
          <Button size="sm" onClick={() => install.mutate("")}>{caddy ? "继续安装 Caddy" : "安装 Caddy"}</Button>
          <p className="text-muted-foreground text-xs">需要 root 权限及空闲的 80、443 端口</p>
        </div>
      )}
      {install.isPending && (
        <div className="surface space-y-3 p-4">
          <div className="flex items-center gap-2 font-medium"><Loader2 className="size-4 animate-spin" />正在发布 Caddy v{state?.bundled}</div>
          <Steps steps={steps} labels={deployLabels} />
        </div>
      )}
      {install.isError && <p role="alert" className="selectable text-destructive break-all">{message(install.error)}</p>}
      {change.isError && !draft && <p role="alert" className="selectable text-destructive break-all">{message(change.error)}</p>}
      {state?.release && !problem && !install.isPending && (
        <>
          <div className="surface flex flex-wrap items-center justify-between gap-3 p-4">
            <div className="flex items-center gap-3">
              <Globe className="text-primary size-5" />
              <span className="font-semibold">Caddy{version && ` v${version}`}</span>
              {withRateLimit && <span className="text-muted-foreground text-xs">含限流模块</span>}
              {caddy && <AppState status={caddy.status} current={caddy.current} className="text-muted-foreground text-xs" />}
            </div>
            <div className="flex flex-wrap gap-1">
              <Confirm
                trigger={<Button size="sm" variant="ghost" disabled={pending}>{version === state.bundled && withRateLimit ? "重新发布" : `发布内置版 v${state.bundled}`}</Button>}
                title={`发布 Caddy v${state.bundled}？`}
                description="将发布含限流模块的内置版并重启 Caddy，所有域名可能短暂中断。已有域名和证书会保留。"
                action="发布"
                onConfirm={() => install.mutate(state.release)}
              />
              <CaddyfileButton serverId={serverId} />
              <Button size="sm" variant="ghost" onClick={() => openApp("logs")}>日志</Button>
              <Button size="sm" variant="outline" onClick={() => openApp("overview")}>管理应用<ArrowUpRight /></Button>
            </div>
          </div>
          <div className="flex items-center justify-between gap-3">
            <p className="text-muted-foreground text-xs leading-5">{state.running ? hint : "Caddy 未运行，请先在应用页启动服务。"}</p>
            <Button size="sm" disabled={disabled || !targets.length} onClick={() => edit()}><Plus />绑定域名</Button>
          </div>
          {state.bindings.length === 0 ? (
            <p className="text-muted-foreground rounded-xl border border-dashed py-12 text-center">
              {targets.length ? "暂无绑定，选择一个应用即可添加域名" : "请先创建一个设置了 HTTP 端口的应用"}
            </p>
          ) : (
            <div className="surface overflow-hidden">
              <Table>
                <TableHeader>
                  <TableRow><TableHead>域名</TableHead><TableHead>目标应用</TableHead><TableHead>HTTPS 证书</TableHead><TableHead /></TableRow>
                </TableHeader>
                <TableBody>
                  {state.bindings.map((b) => {
                    const cert = state.certificates[b.host];
                    const target = targets.find(({ app }) => app.name === b.app);
                    const warning = !target ? "应用不存在" : target.app.port !== b.port ? "端口已更改，请重新绑定" : target.status.active !== "active" ? "未运行" : "";
                    return (
                      <TableRow key={b.host}>
                        <TableCell><Code className="max-w-60">{`https://${b.host}`}</Code></TableCell>
                        <TableCell>
                          {b.app} <span className="text-muted-foreground font-mono text-xs">:{b.port}</span>
                          {b.extraUpstreams && <p className="text-muted-foreground max-w-60 whitespace-normal break-all font-mono text-xs">+ {b.extraUpstreams}</p>}
                          {warning && <p className="text-warning text-xs">{warning}</p>}
                        </TableCell>
                        <TableCell className="text-xs">
                          {cert?.expires ? (
                            <span className="text-success inline-flex items-center gap-1"><LockKeyhole className="size-3" />{cert.expires} 到期</span>
                          ) : (
                            <button type="button" className="text-muted-foreground hover:underline" title={cert?.error} onClick={() => openApp("logs")}>
                              {cert?.invalid ? "验证失败" : state.running ? "等待验证" : "未检测"} · 查看日志
                            </button>
                          )}
                        </TableCell>
                        <TableCell className="text-right">
                          <Button variant="ghost" size="icon" title="编辑绑定" disabled={disabled} onClick={() => edit(b)}><Pencil /></Button>
                          <Confirm
                            trigger={<Button variant="ghost" size="icon" title="解除绑定" disabled={disabled}><Trash2 /></Button>}
                            title={`解除 ${b.host} 的绑定？`}
                            description="将删除该域名的整个站点配置，停止向所有后端转发。应用和 DNS 记录保持不变。"
                            action="解除绑定"
                            destructive
                            onConfirm={() => change.mutate({ revision: state.revision, previous: b.host, value: null })}
                          />
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </>
      )}
      {draft && (
        <Dialog open onOpenChange={(open) => { if (!open && !pending) { change.reset(); setDraft(null); } }}>
          <DialogContent>
            <form className="space-y-5" onSubmit={(event) => { event.preventDefault(); if (!disabled) change.mutate(draft); }}>
              <DialogHeader>
                <DialogTitle>{draft.previous ? "编辑绑定" : "绑定域名"}</DialogTitle>
                <DialogDescription>{hint}</DialogDescription>
              </DialogHeader>
              <div className="space-y-2">
                <Label htmlFor="domain-host">域名</Label>
                <Input id="domain-host" required autoFocus autoCapitalize="none" spellCheck={false} placeholder="ai.example.com"
                  value={draft.value.host} onChange={(e) => setDraft({ ...draft, value: { ...draft.value, host: e.target.value } })} />
              </div>
              <div className="space-y-2">
                <Label htmlFor="domain-target">目标应用</Label>
                <Select value={draft.value.app} onValueChange={(app) => {
                  const port = targets.find((t) => t.app.name === app)?.app.port;
                  if (port) setDraft({ ...draft, value: { ...draft.value, app, port } });
                }}>
                  <SelectTrigger id="domain-target" className="w-full"><SelectValue placeholder="选择应用" /></SelectTrigger>
                  <SelectContent>
                    {targets.map(({ app, status }) => (
                      <SelectItem key={app.name} value={app.name}>{app.name} · 127.0.0.1:{app.port}{status.active === "active" ? "" : "（未运行）"}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p className="text-muted-foreground text-xs leading-5">
                  {draft.value.extraUpstreams
                    ? "此处只修改第一个后端。其他后端和负载均衡策略会保留，可在 Caddyfile 中调整。"
                    : "保存后，域名将转发到目标应用的全部 HTTP 路径。请确认管理后台等敏感页面已有访问控制。"}
                </p>
              </div>
              {change.isError && <p role="alert" className="selectable text-destructive max-h-36 overflow-auto break-all text-sm">{message(change.error)}</p>}
              <DialogFooter>
                <Button type="button" variant="outline" disabled={pending} onClick={() => { change.reset(); setDraft(null); }}>取消</Button>
                <Button disabled={disabled || !draft.value.host.trim() || !targets.some(({ app }) => app.name === draft.value.app && app.port === draft.value.port)}>
                  {change.isPending && <Loader2 className="animate-spin" />}保存并生效
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
}

function CaddyfileButton({ serverId }: { serverId: string }) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button size="sm" variant="ghost"><FileText />查看 Caddyfile</Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-3xl">
        <CaddyfilePreview serverId={serverId} />
      </DialogContent>
    </Dialog>
  );
}

// Mount the query only while the dialog is open. Read the file itself so
// custom directives are visible even if the domain parser rejects a site.
function CaddyfilePreview({ serverId }: { serverId: string }) {
  const file = useQuery({
    queryKey: ["caddyfile", serverId],
    queryFn: () => Apps.readShared(serverId, "caddy", "Caddyfile"),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const content = file.data?.exists ? file.data.content : "";
  async function copy() {
    try {
      await navigator.clipboard.writeText(content);
      toast.success("已复制 Caddyfile");
    } catch (err) {
      toastError(err, "复制失败");
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>Caddyfile</DialogTitle>
        <DialogDescription className="flex items-center gap-2 text-xs">
          <span className="selectable font-mono">caddy/shared/Caddyfile</span>
          <span>只读</span>
        </DialogDescription>
      </DialogHeader>
      {file.isPending ? (
        <p role="status" className="text-muted-foreground flex items-center gap-2 py-6 text-sm"><Loader2 className="size-4 animate-spin" />正在读取配置…</p>
      ) : file.isError ? (
        <p role="alert" className="selectable text-destructive max-h-40 overflow-auto break-all text-sm">{message(file.error)}</p>
      ) : !content ? (
        <p className="text-muted-foreground py-6 text-sm">{file.data.exists ? "Caddyfile 为空" : "未找到 caddy/shared/Caddyfile"}</p>
      ) : (
        <pre tabIndex={0} aria-label="Caddyfile 内容" className="selectable bg-terminal max-h-[60dvh] min-w-0 overflow-auto rounded-lg border p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-all [tab-size:2]">
          {content}
        </pre>
      )}
      <DialogFooter>
        <Button variant="ghost" disabled={file.isFetching} onClick={() => file.refetch()}>
          <RefreshCw className={file.isFetching ? "animate-spin" : undefined} />刷新
        </Button>
        <Button variant="outline" disabled={!content || file.isError || file.isFetching} onClick={copy}><Copy />复制全文</Button>
        <DialogClose asChild><Button>关闭</Button></DialogClose>
      </DialogFooter>
    </>
  );
}
