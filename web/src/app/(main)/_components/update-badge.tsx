"use client";

import { t } from "@/i18n";
import * as React from "react";

import Link from "next/link";

import { ArrowUpCircleIcon } from "lucide-react";

import { api } from "@/lib/api";
import { UPDATES_ENABLED } from "@/lib/updates";

/**
 * The "new version available" hint in the top bar: checked once per full page load; if there is an
 * update it lights up next to the version number and links to the "Version and updates" card in the
 * system settings.
 *
 * The backend caches the GitHub answer for 30 minutes, so checking on every mount is safe. The
 * unauthenticated GitHub API only allows 60 requests per hour per IP; without that cache a few open
 * tabs would use up the quota and a real update could not be looked up.
 *
 * Failures are always silent: the top bar is no place for errors, and "Check for updates" in the
 * settings shows the reason.
 */
export function UpdateBadge() {
  const [latest, setLatest] = React.useState("");

  React.useEffect(() => {
    if (!UPDATES_ENABLED) return;
    let alive = true;
    api
      .checkUpdate()
      .then((r) => {
        // has_update already includes the "versions are comparable" check, so development builds never
        // show this hint.
        if (alive && r.has_update && r.latest) setLatest(r.latest.replace(/^v(?=\d)/, ""));
      })
      .catch(() => {
        // Silent: being offline or rate limited by GitHub should not raise an error in the top bar.
      });
    return () => {
      alive = false;
    };
  }, []);

  if (!latest) return null;

  return (
    <Link
      href="/system/settings"
      title={t(`New version ${latest} found, click to update`, `Nova versão ${latest} disponível, clique para atualizar`)}
      className="inline-flex items-center gap-1.5 rounded-full bg-primary px-2.5 py-1 font-medium text-primary-foreground text-xs transition-opacity hover:opacity-90"
    >
      {/* Pulsing dot: the top bar is crowded and plain text is easy to miss; the animation makes it
          visible at a glance. */}
      <span className="relative flex size-1.5">
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-primary-foreground opacity-75" />
        <span className="relative inline-flex size-1.5 rounded-full bg-primary-foreground" />
      </span>
      <ArrowUpCircleIcon className="size-3.5" />
      <span className="hidden sm:inline">{t("New version ", "Nova versão ")}{latest}</span>
      <span className="sm:hidden">{t("New version", "Nova versão")}</span>
    </Link>
  );
}
