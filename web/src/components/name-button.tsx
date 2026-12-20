// The name of a table's row, which opens its details.
export function NameButton({
  name,
  onClick,
}: {
  name: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="cursor-pointer rounded-sm text-left font-medium underline-offset-4 outline-none hover:text-link hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      {name}
    </button>
  );
}
