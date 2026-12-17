import { type ReactNode, useEffect, useState } from "react";
import { UNAUTHORIZED_EVENT } from "@/api/client";

export function SessionGate({ children }: { children: ReactNode }) {
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    const onUnauthorized = () => setExpired(true);
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);
  if (expired) {
    return (
      <p role="alert" className="p-6 text-muted-foreground">
        Session expired. Re-open the link printed by artio serve.
      </p>
    );
  }
  return <>{children}</>;
}
