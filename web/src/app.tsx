import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { useState } from "react";
import { ApiError } from "@/api/client";
import { ThemeProvider } from "@/components/theme-provider";
import { Toaster } from "@/components/ui/sonner";
import { routeTree } from "./routeTree.gen";

export function createAppRouter(
  queryClient: QueryClient,
  initialPath?: string,
) {
  return createRouter({
    routeTree,
    context: { queryClient },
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
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          // artio runs on this machine: being offline is no reason to wait.
          mutations: { networkMode: "always" },
          queries: {
            networkMode: "always",
            // 4xx errors are final; a 401 must reach the session gate at once.
            retry: (n, e) =>
              !(e instanceof ApiError && e.status < 500) && n < 2,
          },
        },
      }),
  );
  const [router] = useState(() => createAppRouter(queryClient, initialPath));
  return (
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
        <Toaster />
      </QueryClientProvider>
    </ThemeProvider>
  );
}
