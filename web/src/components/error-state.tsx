export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : "Something went wrong.";
}

export function ErrorState({
  error,
  title = "Something went wrong.",
}: {
  error: unknown;
  title?: string;
}) {
  return (
    <div role="alert" className="rounded-md border p-4">
      <p className="font-medium">{title}</p>
      <p className="mt-1 text-sm text-muted-foreground">
        {errorMessage(error)}
      </p>
    </div>
  );
}
