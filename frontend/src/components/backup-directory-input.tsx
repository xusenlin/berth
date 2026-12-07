import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUp, ChevronDown, ChevronRight, Folder } from "lucide-react";
import { Popover } from "radix-ui";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { message } from "@/lib/errors";
import { Servers } from "@/mygo";

export function BackupDirectoryInput({
  serverId,
  home,
  value,
  onChange,
}: {
  serverId: string;
  home: string;
  value: string;
  onChange: (path: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [dir, setDir] = useState(home);
  const [filter, setFilter] = useState("");
  const listing = useQuery({
    queryKey: ["directories", serverId, dir],
    queryFn: () => Servers.directories(serverId, dir),
    enabled: open,
    retry: false,
  });
  const matches = (listing.data ?? []).filter((name) => name.toLowerCase().includes(filter.toLowerCase()));
  function browse(path: string) {
    setDir(path.replace(/\/+$/, "") || "/");
    setFilter("");
  }
  return (
    <Popover.Root
      open={open}
      onOpenChange={(next) => {
        if (next) browse(value.startsWith("/") ? value : home + "/senlinApps");
        setOpen(next);
      }}
    >
      <Popover.Anchor asChild>
        <div className="flex items-center gap-2">
          <Input
            id="task-source"
            className="min-w-0"
            value={value}
            required
            onChange={(e) => onChange(e.target.value)}
          />
          <Popover.Trigger asChild>
            <Button type="button" variant="outline">
              <Folder />
              浏览
              <ChevronDown />
            </Button>
          </Popover.Trigger>
        </div>
      </Popover.Anchor>
      <Popover.Portal>
        <Popover.Content
          align="start"
          sideOffset={4}
          collisionPadding={8}
          aria-label="选择服务器目录"
          className="bg-popover text-popover-foreground z-50 flex max-h-(--radix-popover-content-available-height) w-(--radix-popover-trigger-width) flex-col rounded-md border shadow-md"
        >
          <div className="flex shrink-0 items-center gap-2 border-b p-2">
            <Button
              type="button"
              size="icon"
              variant="ghost"
              title="上一级目录"
              aria-label="上一级目录"
              disabled={dir === "/"}
              onClick={() => browse(dir.slice(0, dir.lastIndexOf("/")) || "/")}
            >
              <ArrowUp />
            </Button>
            <span className="min-w-0 truncate font-mono text-xs" title={dir}>
              {dir}
            </span>
            <Button
              type="button"
              size="sm"
              className="ml-auto shrink-0"
              disabled={!listing.isSuccess}
              onClick={() => {
                onChange(dir);
                setOpen(false);
              }}
            >
              选择此目录
            </Button>
          </div>
          {((listing.data?.length ?? 0) > 12 || filter) && (
            <div className="p-2 pb-0">
              <Input
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder="筛选子目录"
                aria-label="筛选子目录"
              />
            </div>
          )}
          <div key={dir} className="max-h-52 overflow-y-auto p-1">
            {listing.isLoading && <p className="text-muted-foreground p-2 text-sm">正在读取目录…</p>}
            {listing.isError && (
              <p role="alert" className="text-destructive break-all p-2 text-sm">
                {message(listing.error)}
              </p>
            )}
            {listing.isSuccess && matches.length === 0 && (
              <p className="text-muted-foreground p-2 text-sm">{filter ? "没有匹配的子目录" : "没有子目录"}</p>
            )}
            {matches.slice(0, 200).map((name) => (
              <button
                type="button"
                key={name}
                onClick={() => browse((dir === "/" ? "" : dir) + "/" + name)}
                className="hover:bg-accent focus-visible:bg-accent flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm"
              >
                <Folder className="text-muted-foreground size-4 shrink-0" />
                <span className="truncate">{name}</span>
                <ChevronRight className="text-muted-foreground ml-auto size-4 shrink-0" />
              </button>
            ))}
            {matches.length > 200 && (
              <p className="text-muted-foreground px-2 py-1 text-xs">显示前 200 个匹配目录，可输入名称筛选。</p>
            )}
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
