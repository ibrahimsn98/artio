import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it } from "vitest";
import { ModeToggle } from "@/components/mode-toggle";
import { ThemeProvider } from "@/components/theme-provider";

beforeEach(() => {
  localStorage.clear();
  document.documentElement.className = "";
});

it("mode toggle persists to localStorage", async () => {
  render(
    <ThemeProvider>
      <ModeToggle />
    </ThemeProvider>,
  );
  const button = screen.getByRole("button", { name: /theme/i });
  // default is system (light here), so the first click goes to light.
  expect(document.documentElement.classList.contains("light")).toBe(true);
  await userEvent.click(button);
  expect(localStorage.getItem("artio-theme")).toBe("light");
  await userEvent.click(button);
  expect(localStorage.getItem("artio-theme")).toBe("dark");
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  expect(document.documentElement.classList.contains("light")).toBe(false);
  await userEvent.click(button);
  expect(localStorage.getItem("artio-theme")).toBe("system");
});

it("follows prefers-color-scheme when system", () => {
  window.__prefersDark = true;
  render(
    <ThemeProvider>
      <ModeToggle />
    </ThemeProvider>,
  );
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  window.__prefersDark = false;
});
