import { t } from "@/i18n";
import {
  Activity,
  Ban,
  BellRing,
  Bot,
  Brain,
  Bug,
  ClipboardList,
  FileCode2,
  FolderOpen,
  FolderSync,
  LayoutDashboard,
  ListOrdered,
  type LucideIcon,
  MessageSquare,
  Network,
  Plug,
  Radio,
  ScrollText,
  Settings2,
  ShieldAlert,
  Sparkles,
  Target,
  Terminal,
  Wrench,
} from "lucide-react";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  items: NavMainItem[];
}

export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    label: t("Resources", "Recursos"),
    items: [
      { id: "dashboard", title: t("Dashboard", "Dashboard"), url: "/dashboard", icon: LayoutDashboard },
      { id: "chat", title: t("Chat", "Chat"), url: "/chat", icon: MessageSquare },
      { id: "tasks", title: t("Tasks", "Tarefas"), url: "/function/tasks", icon: Target },
      { id: "findings", title: t("Findings", "Findings"), url: "/function/findings", icon: Bug },
      { id: "code", title: t("Code analysis", "Análise de código"), url: "/function/code", icon: FileCode2 },
      { id: "traffic", title: t("Traffic", "Tráfego"), url: "/function/traffic", icon: Activity },
      { id: "commands", title: t("Tool execution", "Execução de tools"), url: "/function/commands", icon: Terminal },
      { id: "llm-records", title: t("LLM Records", "LLM Records"), url: "/function/llm-records", icon: Radio },
      { id: "assets", title: t("Assets", "Ativos"), url: "/function/assets", icon: Network },
      { id: "sync", title: t("Asset sync", "Sincronizar ativos"), url: "/function/sync", icon: FolderSync },
      { id: "workspace", title: t("Workspace", "Workspace"), url: "/function/workspace", icon: FolderOpen },
    ],
  },
  {
    id: 2,
    label: t("System", "Sistema"),
    items: [
      { id: "llm", title: "LLM", url: "/system/llm", icon: Brain },
      { id: "agents", title: "Agent", url: "/system/agents", icon: Bot },
      { id: "mcp", title: "MCP", url: "/system/mcp", icon: Plug },
      { id: "skills", title: "Skill", url: "/system/skills", icon: Sparkles },
      { id: "tools", title: t("Tools", "Tools"), url: "/system/tools", icon: Wrench },
      { id: "wordlists", title: "Wordlists", url: "/system/wordlists", icon: ListOrdered },
      { id: "notify", title: t("Notifications", "Notificações"), url: "/system/notify", icon: BellRing },
      { id: "intercept", title: t("Blocking rules", "Regras de bloqueio"), url: "/system/intercept", icon: ShieldAlert },
      { id: "asset-intercept", title: t("Asset blocking", "Bloqueio de ativos"), url: "/system/intercept/assets", icon: Ban },
      { id: "approvals", title: t("Approvals", "Aprovações"), url: "/system/intercept/approvals", icon: ClipboardList },
      { id: "logs", title: t("Logs", "Logs"), url: "/system/logs", icon: ScrollText },
      { id: "settings", title: t("Settings", "Configurações"), url: "/system/settings", icon: Settings2 },
    ],
  },
];
