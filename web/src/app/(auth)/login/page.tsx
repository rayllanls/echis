"use client";

import { t } from "@/i18n";
import { EchisCobra, EchisLicense, EchisWordmark } from "@/components/echis-brand";
import { LanguageSwitcher } from "@/i18n/language-switcher";
import { useEffect, useRef, useState } from "react";

import { useRouter } from "next/navigation";

import { AlertTriangle, ShieldCheck } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

export default function LoginPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);
  const [agreed, setAgreed] = useState(false);
  const [termsOpen, setTermsOpen] = useState(false);
  const [readToEnd, setReadToEnd] = useState(false);
  const termsBodyRef = useRef<HTMLDivElement>(null);

  // "Agree" can only be clicked after scrolling to the end of the terms (or when they fit without
  // scrolling).
  function handleTermsScroll() {
    const el = termsBodyRef.current;
    if (!el) return;
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 8) setReadToEnd(true);
  }

  useEffect(() => {
    if (!termsOpen) return;
    // Reset on open, and handle content shorter than the screen, which never triggers a scroll.
    setReadToEnd(false);
    const el = termsBodyRef.current;
    if (el && el.scrollHeight <= el.clientHeight + 8) setReadToEnd(true);
  }, [termsOpen]);

  useEffect(() => {
    // Already logged in: go straight to the main screen (a static export has no middleware to do this
    // redirect).
    const token = auth.getToken();
    if (token) {
      // localStorage may still have the credentials after the cookie is gone. Sync first and then make
      // a fresh request, so the server guard or the route cache does not send us back to a login page
      // still in the checking state.
      auth.setToken(token);
      window.location.replace("/function/tasks");
      return;
    }
    api
      .authStatus()
      .then(({ initialized }) => {
        if (!initialized) router.replace("/setup");
      })
      .catch(() => setError(t("Could not connect to the server", "Não foi possível conectar ao servidor")))
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!agreed) {
      setError(t("Read and accept the Terms of Use first", "Leia e aceite os Termos de uso antes de entrar"));
      return;
    }
    setLoading(true);
    setError("");
    try {
      const { token } = await api.login("ECHIS", password);
      auth.setToken(token);
      window.location.replace("/function/tasks");
    } catch {
      setError(t("Wrong username or password", "Usuário ou senha incorretos"));
    } finally {
      setLoading(false);
    }
  }

  if (checking) {
    return (
      <div role="status" className="flex min-h-dvh items-center justify-center text-muted-foreground">
        {t("Checking your session…", "Verificando a sessão…")}
      </div>
    );
  }

  return (
    <div className="flex h-dvh">
      <LanguageSwitcher className="absolute top-4 right-4 z-10" />
      {/* Left panel */}
      <div className="hidden flex-col items-center justify-center gap-10 border-r bg-sidebar p-12 text-center lg:flex lg:w-1/3">
        <div className="relative flex size-80 items-center justify-center">
          <div className="absolute size-80 rounded-full border border-primary/10" />
          <div className="absolute size-60 rounded-full border border-primary/15" />
          <div className="absolute size-40 rounded-full border border-primary/20" />
          <EchisCobra size={288} className="relative" />
        </div>
        <EchisWordmark className="w-72" />
        <EchisLicense />
      </div>

      {/* Right panel */}
      <div className="flex w-full items-center justify-center bg-background p-8 lg:w-2/3">
        <div className="w-full max-w-md space-y-10 py-24 lg:py-32">
          <div className="space-y-4 text-center">
            <h2 className="text-2xl font-medium tracking-tight">{t("Sign in", "Entrar")}</h2>
            <p className="mx-auto max-w-xl text-muted-foreground">{t("Enter your password to continue to Echis", "Digite a senha para continuar no Echis")}</p>
          </div>
          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="username">{t("Username", "Usuário")}</Label>
              <Input id="username" value="ECHIS" readOnly className="bg-muted text-muted-foreground" />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password">{t("Password", "Senha")}</Label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={t("Enter your password", "Digite a senha")}
                autoFocus
                autoComplete="current-password"
              />
            </div>
            <div className="flex items-start gap-2">
              <Checkbox
                id="agree-terms"
                checked={agreed}
                onCheckedChange={(v) => setAgreed(v === true)}
                className="mt-0.5"
              />
              <Label htmlFor="agree-terms" className="text-sm font-normal leading-relaxed text-muted-foreground">
                {t("I have read and accept the ", "Li e aceito os ")}
                <button
                  type="button"
                  onClick={() => setTermsOpen(true)}
                  className="mx-0.5 font-medium text-primary underline-offset-4 hover:underline"
                >
                  {t("Terms of Use", "Termos de uso")}
                </button>
              </Label>
            </div>
            {error && <p className="text-sm text-destructive">{error}</p>}
            <Button type="submit" className="w-full" disabled={loading || !password || !agreed}>
              {loading ? t("Signing in...", "Entrando...") : t("Sign in", "Entrar")}
            </Button>
          </form>
        </div>
      </div>

      <Dialog open={termsOpen} onOpenChange={setTermsOpen}>
        <DialogContent className="gap-0 p-0 sm:max-w-2xl">
          <DialogHeader className="flex-row items-center gap-3 border-b px-6 py-4">
            <div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <ShieldCheck className="size-5" />
            </div>
            <div className="space-y-0.5">
              <DialogTitle className="text-base">{t("Echis: Terms of Use and Disclaimer", "Echis: Termos de uso e isenção de responsabilidade")}</DialogTitle>
              <p className="text-xs text-muted-foreground">
                {t("Version 1.0 · Effective 2026-09-18 · Read all sections before signing in", "Versão 1.0 · Vigência em 18/09/2026 · Leia todos os itens antes de entrar")}
              </p>
            </div>
          </DialogHeader>

          <div
            ref={termsBodyRef}
            onScroll={handleTermsScroll}
            className="max-h-[60vh] space-y-5 overflow-y-auto px-6 py-5 text-sm leading-relaxed text-muted-foreground"
          >
            <p className="rounded-lg border bg-muted/40 p-3 text-foreground/80">
              {t("These Terms of Use and Disclaimer are the agreement between you and the project authors and contributors about the use of this software. Read them carefully before use, especially the highlighted parts on disclaimers, limitation of liability and prohibitions. ", "Estes Termos de uso e isenção de responsabilidade são o acordo entre você e os autores e colaboradores do projeto sobre o uso deste software. Leia com atenção antes de usar, principalmente as partes destacadas sobre isenção, limitação de responsabilidade e proibições. ")}
              <span className="font-medium text-foreground">
                {" "}
                {t("By downloading, installing, accessing or using the software in any way, you confirm that you have read, understood and agreed to all of these terms.", "Ao baixar, instalar, acessar ou usar o software de qualquer forma, você declara que leu, entendeu e aceita todos estes termos.")}
              </span>
            </p>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  1
                </span>
                {t("1. Definitions and license", "1. Definições e licença")}
              </h4>
              <p className="pl-7">
                {t("Echis is open source software derived from ARTEX and released under the GNU Affero General Public License v3.0 (AGPL-3.0). You may use, copy, modify and distribute it under that license. Any derivative work, including services offered to third parties over a network, must also be released under AGPL-3.0 with the complete source code available to its users. The LICENSE file holds the full text.", "O Echis é um programa de código aberto derivado do ARTEX e distribuído sob a GNU Affero General Public License v3.0 (AGPL-3.0). Você pode usar, copiar, modificar e distribuir o software conforme essa licença. Toda obra derivada, incluindo serviços oferecidos a terceiros pela rede, também deve ser licenciada sob a AGPL-3.0 e disponibilizar o código-fonte completo a quem a usa. O texto integral está no arquivo LICENSE.")}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  2
                </span>
                {t("2. Authorized use", "2. Uso autorizado")}
              </h4>
              <p className="pl-7">
                {t("This software is only for personal study, code research, discussion of security principles and technical validation in an isolated local environment that you set up yourself, for non-offensive and non-destructive purposes. Except as expressly allowed in this section, you may not use it for any other purpose.", "Este software serve somente para estudo pessoal, pesquisa de código, discussão de princípios de segurança e validação técnica em um ambiente local isolado montado por você, em atividades não ofensivas e não destrutivas. Fora dos casos expressamente permitidos neste item, você não pode usar o software para outra finalidade.")}
              </p>
            </section>

            <section className="space-y-2">
              <h4 className="flex items-center gap-2 font-medium text-destructive">
                <span className="flex size-5 items-center justify-center rounded-md bg-destructive/10 text-xs font-semibold text-destructive">
                  3
                </span>
                <AlertTriangle className="size-4" />
                {t("3. Prohibited conduct", "3. Condutas proibidas")}
              </h4>
              <ul className="ml-7 list-decimal space-y-1.5 rounded-lg border border-destructive/20 bg-destructive/5 p-3 pl-8 text-foreground/80 marker:text-destructive/70">
                <li>
                  {t("You must not scan, probe, exploit or attack any website, online service or networked system of others or of third parties (with or without authorization, even if the asset is yours);", "É proibido varrer, sondar, explorar ou atacar qualquer site, serviço online ou sistema em rede de terceiros ou de outra pessoa (com ou sem autorização, mesmo que o ativo seja seu);")}
                </li>
                <li>{t("You must not use this software in real penetration tests, attack and defense exercises, red/blue team drills or production environments;", "É proibido usar o software em testes de invasão reais, confrontos de ataque e defesa, exercícios red/blue team ou ambientes de produção;")}</li>
                <li>{t("You must not use this software for intrusion, data theft, extortion, denial of service (DoS/DDoS) or any destructive or criminal activity;", "É proibido usar o software para invasão, roubo de dados, extorsão, negação de serviço (DoS/DDoS) ou qualquer atividade destrutiva ou criminosa;")}</li>
                <li>{t("You must not remove, alter or circumvent any copyright, license or safety notice in the software or its output;", "É proibido remover, alterar ou contornar avisos de autoria, licença ou segurança do software e das suas saídas;")}</li>
                <li>{t("You must not do anything that breaks the laws and regulations of your country or region.", "É proibido praticar qualquer ato contrário às leis e normas do seu país ou região.")}</li>
              </ul>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  4
                </span>
                {t("4. Intellectual property", "4. Propriedade intelectual")}
              </h4>
              <p className="pl-7">
                {t("The copyright and related rights in this software belong to the project authors and contributors, and are granted to you within the limits of AGPL-3.0. These terms grant no other right, express or implied, beyond those of that license.", "Os direitos autorais e demais direitos sobre o software pertencem aos autores e colaboradores do projeto, e são concedidos a você nos limites da AGPL-3.0. Estes termos não concedem, de forma expressa ou implícita, nenhum direito além dos previstos nessa licença.")}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  5
                </span>
                {t("5. Data and privacy", "5. Dados e privacidade")}
              </h4>
              <p className="pl-7">
                {t("This software is open source and self-hosted. The authors run no central service and do not collect or upload your usage data. You control all data created, processed or accessed during use and are responsible for its lawfulness and security, including the consequences of improper handling.", "Este software é de código aberto e instalado por você. Os autores não operam serviço centralizado nem coletam ou enviam seus dados de uso. Você controla todos os dados gerados, tratados ou acessados durante o uso e responde pela legalidade e segurança deles, inclusive pelas consequências de um tratamento inadequado.")}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  6
                </span>
                {t("6. Compliance and legal responsibility", "6. Conformidade e responsabilidade legal")}
              </h4>
              <p className="pl-7">
                {t("You must comply with all laws of your country or region on cybersecurity, data security, personal data protection and computer crime (for example, in mainland China, the Cybersecurity Law, the Data Security Law, the Personal Information Protection Law and related judicial interpretations; in Brazil, the Marco Civil da Internet, the LGPD and the Penal Code). ", "Cabe a você cumprir todas as leis do seu país ou região sobre segurança cibernética, segurança de dados, proteção de dados pessoais e crimes informáticos (por exemplo, na China continental, a Lei de Cibersegurança, a Lei de Segurança de Dados, a Lei de Proteção de Informações Pessoais e as interpretações judiciais; no Brasil, o Marco Civil da Internet, a LGPD e o Código Penal). ")}
                <span className="font-medium text-foreground">
                  {" "}
                  {t("All legal responsibility and consequences arising from your violation of those laws or of these terms are yours alone and have no connection with the authors and contributors of this software.", "A responsabilidade por violar essas leis ou estes termos é exclusivamente sua, sem vínculo com os autores e colaboradores do software.")}
                </span>
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  7
                </span>
                {t("7. Disclaimer and limitation of liability", "7. Isenção e limitação de responsabilidade")}
              </h4>
              <p className="pl-7">
                {t("The software is provided \"AS IS\" and \"AS AVAILABLE\", without any express or implied warranty, including merchantability, fitness for a particular purpose, accuracy and non-infringement. To the maximum extent permitted by law, the authors and contributors are not liable for any direct, indirect, incidental, special or consequential damage from the use of or inability to use the software (whether or not used properly), including data loss, system damage, business interruption, lost profits or legal disputes.", "O software é fornecido \"no estado em que se encontra\" e \"conforme disponível\", sem garantia expressa ou implícita, incluindo comercialização, adequação a um fim específico, exatidão e não violação de direitos. No limite permitido pela lei, os autores e colaboradores não respondem por danos diretos, indiretos, incidentais, especiais ou consequentes do uso ou da impossibilidade de uso (adequado ou não), como perda de dados, dano a sistemas, interrupção de negócios, lucros cessantes ou disputas judiciais.")}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  8
                </span>
                {t("8. Changes and interpretation", "8. Alterações e interpretação")}
              </h4>
              <p className="pl-7">
                {t("The authors may update these terms as laws or the project require. The new version is published with the project and takes effect on publication; continuing to use the software means you accept it. To the extent permitted by law, the authors have the final right of interpretation. If any section is found invalid, the others remain in effect.", "Os autores podem atualizar estes termos conforme a lei ou a evolução do projeto. A nova versão é publicada junto com o projeto e vale a partir da publicação; continuar usando o software significa aceitá-la. No limite permitido pela lei, a interpretação final cabe aos autores. A invalidade de um item não afeta os demais.")}
              </p>
            </section>
          </div>

          <DialogFooter className="mx-0 mb-0 flex-col items-stretch gap-2 rounded-b-xl px-6 sm:flex-row sm:items-center sm:justify-between">
            <p className="text-xs text-muted-foreground">
              {readToEnd ? t("You have reached the end of the terms", "Você chegou ao fim dos termos") : t("Scroll to the end to confirm", "Role até o fim para confirmar")}
            </p>
            <DialogClose asChild>
              <Button
                type="button"
                disabled={!readToEnd}
                onClick={() => {
                  setAgreed(true);
                  setError("");
                }}
              >
                {t("I have read and accept all the terms", "Li e aceito todos os termos")}
              </Button>
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
