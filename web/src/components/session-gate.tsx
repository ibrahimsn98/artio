import { type ReactNode, useEffect, useState } from "react";
import { UNAUTHORIZED_EVENT } from "@/api/client";
import { CopyCommand } from "@/components/copy-command";
import { Logo } from "@/components/logo";

// Shown for an ended session and for a login link that was already used or is
// wrong: the server sends those browsers here too (refuseLogin in security.go).
// All three have the same way back, a new link.
function SignedOut() {
  return (
    <main className="grid min-h-svh place-items-center p-6">
      <div className="w-full max-w-md space-y-6">
        <div className="flex items-center gap-2.5 text-lg font-semibold">
          <Logo className="size-7" />
          artio
        </div>
        <div role="alert" className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">
            You're signed out
          </h1>
          <p className="text-muted-foreground">
            The login link works once, and it signs you in only until artio
            stops. Restart artio to get a new link.
          </p>
        </div>
        <ol className="list-decimal space-y-3 pl-5 text-sm marker:text-muted-foreground">
          <li>
            In the terminal where artio is running, press{" "}
            <kbd className="whitespace-nowrap font-sans">Ctrl-C</kbd>.
          </li>
          <li className="space-y-2">
            <p>Start it again:</p>
            <CopyCommand command="artio serve" />
          </li>
          <li>
            Your browser opens artio. If it doesn't, open the link shown in the
            terminal.
          </li>
        </ol>
      </div>
    </main>
  );
}

export function SessionGate({ children }: { children: ReactNode }) {
  const [signedOut, setSignedOut] = useState(false);
  useEffect(() => {
    const onUnauthorized = () => setSignedOut(true);
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);
  return signedOut ? <SignedOut /> : children;
}
