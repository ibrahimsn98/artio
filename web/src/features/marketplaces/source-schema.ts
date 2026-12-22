import { z } from "zod";

// "unknown" is a read-only value reported for foreign sources; it is never
// something a user can add.
export const SOURCE_TYPES = ["github", "git", "url", "local"] as const;
export type SourceType = (typeof SOURCE_TYPES)[number];

// What the form calls each type, an example of one, and what to say when a
// value is not one.
export const SOURCES: Record<
  SourceType,
  { label: string; example: string; error: string }
> = {
  github: {
    label: "GitHub repository",
    example: "owner/repo",
    error: "Enter the repository as owner/repo.",
  },
  git: {
    label: "Git address",
    example: "https://example.com/team/plugins.git",
    error:
      "Enter an address that starts with https://, http://, ssh:// or git@host:",
  },
  url: {
    label: "Web address",
    example: "https://example.com/marketplace.json",
    error: "Enter an address that starts with https:// or http://",
  },
  local: {
    label: "Folder on this computer",
    example: "/path/to/marketplace",
    error: "Enter the full path of the folder, starting with /",
  },
};

// Mirrors MarketplaceSource.Validate in internal/domain/marketplace.go; the
// server stays the authority, this only saves a round trip.
const GITHUB_REPO = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

function isGithubRepo(s: string): boolean {
  return (
    GITHUB_REPO.test(s) &&
    s.split("/").every((p) => p !== "." && p !== ".." && !p.startsWith("-"))
  );
}

// A prefix alone (e.g. "https://") is not a value.
function hasAnyPrefix(s: string, ...prefixes: string[]): boolean {
  return prefixes.some((p) => s.length > p.length && s.startsWith(p));
}

// git@host:path
function isScpLike(s: string): boolean {
  return /^git@[^:/]+:./.test(s);
}

const VALID: Record<SourceType, (value: string) => boolean> = {
  github: isGithubRepo,
  git: (v) => hasAnyPrefix(v, "https://", "http://", "ssh://") || isScpLike(v),
  url: (v) => hasAnyPrefix(v, "https://", "http://"),
  local: (v) => v.startsWith("/"),
};

// Claude Code's own way of giving a branch, "owner/repo#beta": artio takes
// the branch from its own field, as the CLI takes it from --ref.
function isRepoAtBranch(value: string): boolean {
  const at = value.indexOf("#");
  return at >= 0 && isGithubRepo(value.slice(0, at));
}

// The schema of the source form. branchField says whether the form shows
// "Branch, tag or commit": when it does, a GitHub repository written with a
// "#branch" is pointed to that field.
export function sourceSchema(branchField: boolean) {
  return z
    .object({
      type: z.enum(SOURCE_TYPES),
      value: z.string(),
      ref: z
        .string()
        .refine((v) => !v.startsWith("-"), "This cannot start with a dash.")
        .optional(),
    })
    .superRefine(({ type, value }, ctx) => {
      if (!VALID[type](value)) {
        ctx.addIssue({
          code: "custom",
          path: ["value"],
          message:
            branchField && type === "github" && isRepoAtBranch(value)
              ? 'Enter the repository as owner/repo, and the branch in "Branch, tag or commit".'
              : SOURCES[type].error,
        });
      }
    });
}

export const marketplaceSourceSchema = sourceSchema(false);
