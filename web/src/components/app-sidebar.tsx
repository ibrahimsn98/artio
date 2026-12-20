import { useQuery } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
import {
  CircleArrowUpIcon,
  LayoutDashboardIcon,
  SettingsIcon,
} from "lucide-react";
import { toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { Logo } from "@/components/logo";
import { ToolTile } from "@/components/tool-tile";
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
import { landingTab } from "@/lib/capabilities";
import { cn } from "@/lib/utils";

type Tool = components["schemas"]["Tool"];

// The page you are on, in the accent color.
const ACTIVE =
  "data-active:bg-primary-soft data-active:text-link data-active:hover:bg-primary-soft data-active:hover:text-link";

// How many updates are available, next to a link. Nothing when there are none.
function UpdatesBadge({ available }: { available: number }) {
  if (available === 0) return null;
  return (
    <SidebarMenuBadge className="rounded-full bg-warning-soft px-1.5 font-semibold text-warning peer-hover/menu-button:text-warning peer-data-active/menu-button:text-warning">
      {available}
      <span className="sr-only">
        {available === 1 ? " update" : " updates"}
      </span>
    </SidebarMenuBadge>
  );
}

function ToolItem({
  tool,
  pathname,
  available,
}: {
  tool: Tool;
  pathname: string;
  available: number;
}) {
  const link = (
    <SidebarMenuButton
      asChild
      isActive={pathname.startsWith(`/tools/${tool.id}/`)}
      className={cn(ACTIVE, !tool.detected && "text-muted-foreground")}
    >
      <Link
        to="/tools/$toolId/$tab"
        params={{ toolId: tool.id, tab: landingTab(tool) }}
      >
        <ToolTile id={tool.id} className={tool.detected ? "" : "opacity-45"} />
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
            <span title={tool.configDir}>
              {`${tool.name} not found at ${tool.displayDir}.`}
            </span>
          </TooltipContent>
        </Tooltip>
      )}
      <UpdatesBadge available={available} />
    </SidebarMenuItem>
  );
}

export function AppSidebar() {
  const tools = useQuery(toolsQuery());
  const updates = useQuery(updatesQuery());
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const available =
    updates.data?.items.filter((i) => i.state === "available") ?? [];

  return (
    <Sidebar>
      <SidebarHeader>
        <h1 className="flex items-center gap-2.5 px-2 py-1 text-lg font-semibold tracking-tight">
          <Logo />
          artio
        </h1>
      </SidebarHeader>
      <SidebarContent>
        <nav aria-label="Main" className="contents">
          <SidebarGroup>
            <SidebarGroupContent>
              <SidebarMenu>
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={pathname === "/"}
                    className={ACTIVE}
                  >
                    <Link to="/">
                      <LayoutDashboardIcon />
                      <span>Overview</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={pathname === "/updates"}
                    className={ACTIVE}
                  >
                    <Link to="/updates">
                      <CircleArrowUpIcon />
                      <span>Updates</span>
                    </Link>
                  </SidebarMenuButton>
                  <UpdatesBadge available={available.length} />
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
                    <ToolItem
                      key={tool.id}
                      tool={tool}
                      pathname={pathname}
                      available={
                        available.filter((i) => i.tool === tool.id).length
                      }
                    />
                  ))
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
          <SidebarGroup className="mt-auto">
            <SidebarGroupContent>
              <SidebarMenu>
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={pathname === "/settings"}
                    className={ACTIVE}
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
