import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "Echis",
  version: packageJson.version,
  copyright: `© ${currentYear}, Echis. Derivado do ARTEX.`,
  meta: {
    title: "Echis: console de pentest com agentes",
    description: "Console de testes de segurança com agentes de IA, para laboratório",
  },
};
