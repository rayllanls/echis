import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "Echis",
  version: packageJson.version,
  copyright: `© ${currentYear}, Echis. Based on ARTEX.`,
  meta: {
    title: "Echis: agent pentest console",
    description: "AI agent security testing console for lab use",
  },
};
