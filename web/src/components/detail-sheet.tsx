import type { ReactNode } from "react";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useReturnFocus } from "@/lib/use-return-focus";

// A side sheet about one thing from a table. The title and the actions stay in
// view while the rest scrolls. Mount it only while it is open.
export function DetailSheet({
  title,
  badges,
  description,
  actions,
  onClose,
  children,
}: {
  title: string;
  badges?: ReactNode;
  description: string;
  actions?: ReactNode;
  onClose: () => void;
  children: ReactNode;
}) {
  const returnFocus = useReturnFocus();
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <SheetContent
        onCloseAutoFocus={returnFocus}
        className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl"
      >
        <SheetHeader className="border-b pr-14 sm:px-6 sm:pr-14">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <SheetTitle className="text-lg font-semibold wrap-anywhere">
              {title}
            </SheetTitle>
            {badges}
          </div>
        </SheetHeader>
        <div className="min-h-0 flex-1 space-y-6 overflow-y-auto p-4 sm:p-6">
          {/* In here because it can be long: it must not push the rest out. */}
          <SheetDescription className="wrap-anywhere">
            {description}
          </SheetDescription>
          {children}
        </div>
        {actions ? (
          <SheetFooter className="flex-row flex-wrap border-t sm:px-6">
            {actions}
          </SheetFooter>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}

export function DetailList({ children }: { children: ReactNode }) {
  return (
    <dl className="grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-6 gap-y-2">
      {children}
    </dl>
  );
}

// One line of a DetailList. Nothing when there is no value.
export function Detail({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  if (!children) return null;
  return (
    <>
      <dt className="wrap-anywhere text-muted-foreground">{label}</dt>
      <dd className="wrap-anywhere">{children}</dd>
    </>
  );
}
