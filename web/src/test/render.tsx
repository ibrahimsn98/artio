import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ComponentType, ReactNode } from "react";
import { useState } from "react";
import type { TableSearch } from "@/components/data-table";
import type { TabViewProps } from "@/components/tab-views";
import { ThemeProvider } from "@/components/theme-provider";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { UpdateAllProvider } from "@/features/updates/update-all";
import { toolById } from "./fixtures";

// Renders a tab view with a real query client and URL-less table search state.
export function renderTab(
  View: ComponentType<TabViewProps>,
  toolId: string,
  initial: TableSearch = {},
) {
  function Host() {
    const [search, setSearch] = useState<TableSearch>(initial);
    return (
      <View
        tool={toolById(toolId)}
        search={search}
        onSearchChange={setSearch}
      />
    );
  }
  const queryClient = new QueryClient();
  const result = render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <UpdateAllProvider>
            <Host />
          </UpdateAllProvider>
        </TooltipProvider>
        <Toaster />
      </QueryClientProvider>
    </ThemeProvider>,
  );
  return { ...result, queryClient };
}

// Renders any element with a real query client, tooltips and toasts.
export function renderWithClient(ui: ReactNode) {
  const queryClient = new QueryClient();
  const result = render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <UpdateAllProvider>{ui}</UpdateAllProvider>
        </TooltipProvider>
        <Toaster />
      </QueryClientProvider>
    </ThemeProvider>,
  );
  return { ...result, queryClient };
}
