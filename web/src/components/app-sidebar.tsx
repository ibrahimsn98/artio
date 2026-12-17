import { useQuery } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
import { BellIcon, LayoutDashboardIcon, SettingsIcon } from "lucide-react";
import { toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
} from "@/components/ui/sidebar";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { supports, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

const TAB_ORDER: Tab[] = ["marketplaces", "plugins", "skills", "mcp"];

// Plugins is the preferred landing tab; otherwise the first listable one.
function landingTab(tool: Tool): Tab {
  if (supports(tool, "plugins", "list")) return "plugins";
  return TAB_ORDER.find((t) => supports(tool, t, "list")) ?? "plugins";
}

function ToolItem({ tool, pathname }: { tool: Tool; pathname: string }) {
  const link = (
    <SidebarMenuButton
      asChild
      isActive={pathname.startsWith(`/tools/${tool.id}/`)}
      className={tool.detected ? undefined : "text-muted-foreground"}
    >
      <Link
        to="/tools/$toolId/$tab"
        params={{ toolId: tool.id, tab: landingTab(tool) }}
      >
        <span>{tool.name}</span>
      </Link>
    </SidebarMenuButton>
  );
  return (
    <SidebarMenuItem>
      {tool.detected ? (
        link
      ) : (
        <Tooltip>
          <TooltipTrigger asChild>{link}</TooltipTrigger>
          <TooltipContent side="right">
            {`${tool.name} not found at ${tool.configDir}.`}
          </TooltipContent>
        </Tooltip>
      )}
    </SidebarMenuItem>
  );
}

export function AppSidebar() {
  const tools = useQuery(toolsQuery());
  const updates = useQuery(updatesQuery());
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const available =
    updates.data?.items.filter((i) => i.state === "available").length ?? 0;

  return (
    <Sidebar>
      <SidebarHeader>
        <h1 className="px-2 py-1 text-lg font-semibold">artio</h1>
      </SidebarHeader>
      <SidebarContent>
        <nav aria-label="Main" className="contents">
          <SidebarGroup>
            <SidebarGroupContent>
              <SidebarMenu>
                <SidebarMenuItem>
                  <SidebarMenuButton asChild isActive={pathname === "/"}>
                    <Link to="/">
                      <LayoutDashboardIcon />
                      <span>Overview</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
                <SidebarMenuItem>
                  <SidebarMenuButton asChild isActive={pathname === "/updates"}>
                    <Link to="/updates">
                      <BellIcon />
                      <span>Updates</span>
                    </Link>
                  </SidebarMenuButton>
                  {available > 0 ? (
                    <SidebarMenuBadge>{available}</SidebarMenuBadge>
                  ) : null}
                </SidebarMenuItem>
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
          <SidebarGroup>
            <SidebarGroupLabel>Tools</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {tools.isPending ? (
                  <SidebarMenuSkeleton />
                ) : (
                  tools.data?.map((tool) => (
                    <ToolItem key={tool.id} tool={tool} pathname={pathname} />
                  ))
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
          <SidebarGroup>
            <SidebarGroupContent>
              <SidebarMenu>
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={pathname === "/settings"}
                  >
                    <Link to="/settings">
                      <SettingsIcon />
                      <span>Settings</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        </nav>
      </SidebarContent>
    </Sidebar>
  );
}
