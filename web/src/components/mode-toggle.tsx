import { MonitorIcon, MoonIcon, SunIcon } from "lucide-react";
import { type Theme, useTheme } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";

const next: Record<Theme, Theme> = {
  system: "light",
  light: "dark",
  dark: "system",
};

const icons = { light: SunIcon, dark: MoonIcon, system: MonitorIcon };

export function ModeToggle() {
  const { theme, setTheme } = useTheme();
  const Icon = icons[theme];
  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={`Theme: ${theme}. Switch to ${next[theme]}.`}
      onClick={() => setTheme(next[theme])}
    >
      <Icon />
    </Button>
  );
}
