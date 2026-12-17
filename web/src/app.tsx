import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { useState } from "react";
import { Toaster } from "@/components/ui/sonner";
import { routeTree } from "./routeTree.gen";

export function createAppRouter(initialPath?: string) {
  return createRouter({
    routeTree,
    history: initialPath
      ? createMemoryHistory({ initialEntries: [initialPath] })
      : undefined,
  });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}

export function App({ initialPath }: { initialPath?: string }) {
  const [queryClient] = useState(() => new QueryClient());
  const [router] = useState(() => createAppRouter(initialPath));
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
      <Toaster />
    </QueryClientProvider>
  );
}
