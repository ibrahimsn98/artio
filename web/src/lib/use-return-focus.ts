import { useState } from "react";

// What to focus once a dialog closes: the control that opened it. An item of
// an open menu is gone by then, so its menu's button stands in for it.
function currentOpener(): HTMLElement | null {
  const active = document.activeElement;
  const menu = active?.closest("[role=menu]");
  const opener = menu
    ? document.getElementById(menu.getAttribute("aria-labelledby") ?? "")
    : active;
  return opener instanceof HTMLElement ? opener : null;
}

// Radix returns the focus to a dialog's trigger. Our dialogs have none: they
// open from state. Call this in a component that mounts with the dialog, and
// pass the result to its content as onCloseAutoFocus.
export function useReturnFocus(): (event: Event) => void {
  const [opener] = useState(currentOpener);
  return (event) => {
    event.preventDefault();
    opener?.focus();
  };
}
