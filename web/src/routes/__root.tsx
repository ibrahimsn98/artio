import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { AppSidebar } from "@/components/app-sidebar";
import { ModeToggle } from "@/components/mode-toggle";
import { SessionGate } from "@/components/session-gate";
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import { TooltipProvider } from "@/components/ui/tooltip";
import { UpdateAllProvider } from "@/features/updates/update-all";
import { useCheckOnOpen } from "@/features/updates/use-check-on-open";

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()(
  {
    component: RootLayout,
  },
);

function RootLayout() {
  useCheckOnOpen();
  return (
    <SessionGate>
      <TooltipProvider>
        <UpdateAllProvider>
          <SidebarProvider>
            <AppSidebar />
            <SidebarInset className="min-w-0">
              <header className="flex h-12 items-center gap-2 border-b px-4">
                <SidebarTrigger />
                <div className="ml-auto">
                  <ModeToggle />
                </div>
              </header>
              <div className="mx-auto w-full min-w-0 max-w-6xl flex-1 p-4 md:p-6">
                <Outlet />
              </div>
            </SidebarInset>
          </SidebarProvider>
        </UpdateAllProvider>
      </TooltipProvider>
    </SessionGate>
  );
}
