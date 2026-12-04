import { useState } from "react";
import { Bot, Palette, Plus, Server as ServerIcon } from "lucide-react";
import { AppearanceDialog } from "@/components/appearance-dialog";
import { Logo } from "@/components/logo";
import { MCPDialog } from "@/components/mcp-dialog";
import { ServerDialog } from "@/components/server-dialog";
import { SortableList, useSortableRow } from "@/components/sortable-list";
import { ServerDot } from "@/components/status";
import { Button } from "@/components/ui/button";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
} from "@/components/ui/sidebar";
import { useAgentCalls } from "@/lib/agent";
import { useNav } from "@/lib/nav";
import type { ServerView } from "@/mygo";
import { cn } from "@/lib/utils";

export function AppSidebar({ servers, loading, onReorder }: {
  servers: ServerView[];
  loading: boolean;
  onReorder: (ids: string[]) => void;
}) {
  const [adding, setAdding] = useState(false);
  const [appearance, setAppearance] = useState(false);
  const [agents, setAgents] = useState(false);

  return (
    <Sidebar>
      {/* Room for the traffic lights; the strip moves the window. */}
      <SidebarHeader className="drag h-11 shrink-0 flex-row items-center gap-2 pl-[max(calc(var(--mygo-titlebar-inset-left,0px)+10px),0.75rem)]">
        <Logo className="size-5 shadow-sm" />
        <span className="text-sm font-semibold tracking-tight">Berth</span>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>
            服务器
            {servers.length > 0 && <span className="ml-1.5 tabular-nums">{servers.length}</span>}
          </SidebarGroupLabel>
          <SidebarGroupAction title="添加服务器" onClick={() => setAdding(true)}>
            <Plus />
          </SidebarGroupAction>
          <SidebarGroupContent>
            <SortableList ids={servers.map((view) => view.server.id)} onReorder={onReorder}>
              <SidebarMenu className="gap-1">
                {loading &&
                  Array.from({ length: 3 }, (_, i) => (
                    <SidebarMenuItem key={i}>
                      <SidebarMenuSkeleton showIcon className="h-12" />
                    </SidebarMenuItem>
                  ))}
                {servers.map((view) => (
                  <ServerRow key={view.server.id} view={view} canSort={servers.length > 1} />
                ))}
                {!loading && servers.length === 0 && (
                  <SidebarMenuItem>
                    <button
                      onClick={() => setAdding(true)}
                      className="text-muted-foreground hover:text-foreground hover:border-primary/50 hover:bg-sidebar-accent flex w-full flex-col items-center gap-2 rounded-xl border border-dashed px-3 py-6 text-xs transition-colors"
                    >
                      <ServerIcon className="size-5" />
                      还没有服务器，点击添加
                    </button>
                  </SidebarMenuItem>
                )}
              </SidebarMenu>
            </SortableList>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter className="flex-row items-center justify-between border-t">
        <Button variant="ghost" size="sm" className="text-muted-foreground hover:text-foreground" onClick={() => setAdding(true)}>
          <Plus />
          添加服务器
        </Button>
        <div className="flex items-center">
          <Button
            variant="ghost"
            size="icon"
            className="text-muted-foreground hover:text-foreground size-8"
            title="Agent 接入（MCP）"
            onClick={() => setAgents(true)}
          >
            <Bot />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="text-muted-foreground hover:text-foreground size-8"
            title="外观"
            onClick={() => setAppearance(true)}
          >
            <Palette />
          </Button>
        </div>
      </SidebarFooter>
      <ServerDialog open={adding} onOpenChange={setAdding} />
      <AppearanceDialog open={appearance} onOpenChange={setAppearance} />
      <MCPDialog open={agents} onOpenChange={setAgents} />
    </Sidebar>
  );
}

function ServerRow({ view, canSort }: { view: ServerView; canSort: boolean }) {
  const { server } = view;
  const { route, go } = useNav();
  const calls = useAgentCalls();
  const active = route.server === server.id;
  const busy = calls.some((c) => c.state === "running" && c.server === server.id);
  const { ref, style, activator, isDragging } = useSortableRow(server.id, canSort);

  return (
    <SidebarMenuItem ref={ref} style={style} className={cn(isDragging && "bg-sidebar z-10 rounded-md shadow-md")}>
      <SidebarMenuButton
        {...activator}
        onKeyDown={(event) => {
          if (event.code === "Space") activator?.onKeyDown?.(event);
        }}
        size="lg"
        isActive={active}
        onClick={() => go({ server: server.id })}
        className={cn(
          "data-[active=true]:shadow-surface data-[active=true]:bg-sidebar-accent gap-3 transition-colors",
          canSort && "cursor-grab",
          isDragging && "cursor-grabbing",
        )}
        title={`${server.user}@${server.host}:${server.port}${canSort ? "\n拖动排序，或按空格后用上下方向键移动" : ""}`}
      >
        <div
          className={cn(
            "relative flex size-8 shrink-0 items-center justify-center rounded-lg border shadow-xs transition-colors",
            active ? "bg-primary border-primary text-primary-foreground" : "bg-background text-muted-foreground",
            busy && "agent-busy",
          )}
        >
          <ServerIcon className="size-4" />
          <ServerDot
            status={view.offline ? "disconnected" : view.status}
            className={cn("absolute -right-0.5 -bottom-0.5 size-2.5 ring-2", active ? "ring-sidebar-accent" : "ring-sidebar")}
          />
        </div>
        <div className="min-w-0 flex-1 leading-tight">
          <div className="truncate text-sm font-medium">{server.name}</div>
          <div className="text-muted-foreground truncate text-xs">
            {server.user}@{server.host}
          </div>
        </div>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
