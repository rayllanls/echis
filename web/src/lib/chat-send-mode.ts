"use client";

import { t } from "@/i18n";
import * as React from "react";

import { getLocalStorageValue, setLocalStorageValue } from "@/lib/local-storage.client";

// Send/new line keys of the conversation input. A frontend-only preference: it only lives in
// localStorage, is not in the database and does not follow the account, so another browser needs it
// set again. See ARTEX issue #39: 0.3.2 changed sending from Ctrl+Enter to Enter, and this brings the
// old key back as an option.
export type ChatSendMode = "enter" | "ctrl-enter";

export const CHAT_SEND_MODE_KEY = "echis_chat_send_mode";
export const DEFAULT_CHAT_SEND_MODE: ChatSendMode = "enter";

export const CHAT_SEND_MODE_OPTIONS: { value: ChatSendMode; label: string }[] = [
  { value: "enter", label: t("Enter to send, Shift+Enter for a new line", "Enter envia, Shift+Enter quebra linha") },
  { value: "ctrl-enter", label: t("Ctrl+Enter to send, Enter for a new line", "Ctrl+Enter envia, Enter quebra linha") },
];

function parseMode(raw: string | null): ChatSendMode {
  return raw === "ctrl-enter" || raw === "enter" ? raw : DEFAULT_CHAT_SEND_MODE;
}

// Subscribers in the same tab. localStorage's storage event only fires in "other" tabs, so after a
// change in the settings this page is notified through emit; otherwise the inputs would need a reload.
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  window.addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
}

// Returns a string literal, which Object.is compares by value, so useSyncExternalStore does not loop.
function getSnapshot(): ChatSendMode {
  return parseMode(getLocalStorageValue(CHAT_SEND_MODE_KEY));
}

// The server has no localStorage: render the default first, and getSnapshot corrects it after
// hydration.
function getServerSnapshot(): ChatSendMode {
  return DEFAULT_CHAT_SEND_MODE;
}

export function useChatSendMode(): ChatSendMode {
  return React.useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
}

export function setChatSendMode(mode: ChatSendMode) {
  setLocalStorageValue(CHAT_SEND_MODE_KEY, mode);
  for (const listener of listeners) listener();
}

// shouldSubmitOnKey decides whether a key press should send.
// isComposing / keyCode 229 means an input method (IME) is choosing characters and must be let
// through, or the Enter that picks a word would send the message.
// enter mode only excludes Shift, exactly as in 0.3.2, so nothing changes for those who keep the
// default.
// ctrl-enter mode accepts both Ctrl and Cmd (macOS).
export function shouldSubmitOnKey(e: React.KeyboardEvent, mode: ChatSendMode): boolean {
  if (e.key !== "Enter") return false;
  if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return false;
  if (mode === "ctrl-enter") return e.ctrlKey || e.metaKey;
  return !e.shiftKey;
}
