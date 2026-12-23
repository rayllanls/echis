"use client";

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

  // 滚动到条款底部（含无需滚动即可完整展示的情况）方可点击「同意」。
  function handleTermsScroll() {
    const el = termsBodyRef.current;
    if (!el) return;
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 8) setReadToEnd(true);
  }

  useEffect(() => {
    if (!termsOpen) return;
    // 打开时重置，并处理内容本就不足一屏、无法触发滚动的场景。
    setReadToEnd(false);
    const el = termsBodyRef.current;
    if (el && el.scrollHeight <= el.clientHeight + 8) setReadToEnd(true);
  }, [termsOpen]);

  useEffect(() => {
    // 已登录直接进主界面（静态导出下无 middleware 代劳这层跳转）。
    const token = auth.getToken();
    if (token) {
      // localStorage 可能仍有凭据但 cookie 已丢失。先同步，再发起全新请求，
      // 避免服务端守卫或路由缓存把跳转送回仍处于 checking 状态的登录页。
      auth.setToken(token);
      window.location.replace("/function/tasks");
      return;
    }
    api
      .authStatus()
      .then(({ initialized }) => {
        if (!initialized) router.replace("/setup");
      })
      .catch(() => setError("Não foi possível conectar ao servidor"))
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!agreed) {
      setError("Leia e aceite os Termos de uso antes de entrar");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const { token } = await api.login("ARTEX", password);
      auth.setToken(token);
      window.location.replace("/function/tasks");
    } catch {
      setError("Usuário ou senha incorretos");
    } finally {
      setLoading(false);
    }
  }

  if (checking) {
    return (
      <div role="status" className="flex min-h-dvh items-center justify-center text-muted-foreground">
        Verificando a sessão…
      </div>
    );
  }

  return (
    <div className="flex h-dvh">
      {/* Left panel */}
      <div className="hidden flex-col items-center justify-center bg-primary p-12 text-center lg:flex lg:w-1/3">
        <div className="relative flex items-center justify-center">
          <div className="absolute size-80 rounded-full border border-primary-foreground/10" />
          <div className="absolute size-60 rounded-full border border-primary-foreground/15" />
          <div className="absolute size-40 rounded-full border border-primary-foreground/20" />
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/logo.png" alt="Echis" width={160} height={160} className="relative" />
        </div>
      </div>

      {/* Right panel */}
      <div className="flex w-full items-center justify-center bg-background p-8 lg:w-2/3">
        <div className="w-full max-w-md space-y-10 py-24 lg:py-32">
          <div className="space-y-4 text-center">
            <h2 className="text-2xl font-medium tracking-tight">Entrar</h2>
            <p className="mx-auto max-w-xl text-muted-foreground">Digite a senha para continuar no Echis</p>
          </div>
          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="username">Usuário</Label>
              <Input id="username" value="ARTEX" readOnly className="bg-muted text-muted-foreground" />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password">Senha</Label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Digite a senha"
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
                Li e aceito os{" "}
                <button
                  type="button"
                  onClick={() => setTermsOpen(true)}
                  className="mx-0.5 font-medium text-primary underline-offset-4 hover:underline"
                >
                  Termos de uso
                </button>
              </Label>
            </div>
            {error && <p className="text-sm text-destructive">{error}</p>}
            <Button type="submit" className="w-full" disabled={loading || !password || !agreed}>
              {loading ? "Entrando..." : "Entrar"}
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
              <DialogTitle className="text-base">Echis: Termos de uso e isenção de responsabilidade</DialogTitle>
              <p className="text-xs text-muted-foreground">
                Versão 1.0 · Vigência em 18/09/2026 · Leia todos os itens antes de entrar
              </p>
            </div>
          </DialogHeader>

          <div
            ref={termsBodyRef}
            onScroll={handleTermsScroll}
            className="max-h-[60vh] space-y-5 overflow-y-auto px-6 py-5 text-sm leading-relaxed text-muted-foreground"
          >
            <p className="rounded-lg border bg-muted/40 p-3 text-foreground/80">
              Estes Termos de uso e isenção de responsabilidade são o acordo entre você e os autores e colaboradores do
              projeto sobre o uso deste software. Leia com atenção antes de usar, principalmente as partes destacadas
              sobre isenção, limitação de responsabilidade e proibições.
              <span className="font-medium text-foreground">
                {" "}
                Ao baixar, instalar, acessar ou usar o software de qualquer forma, você declara que leu, entendeu e
                aceita todos estes termos.
              </span>
            </p>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  1
                </span>
                Definições e licença
              </h4>
              <p className="pl-7">
                O Echis é um programa de código aberto derivado do ARTEX e distribuído sob a GNU Affero General Public License v3.0 (AGPL-3.0). Você pode usar, copiar, modificar e distribuir o software conforme essa licença. Toda obra derivada, incluindo serviços oferecidos a terceiros pela rede, também deve ser licenciada sob a AGPL-3.0 e disponibilizar o código-fonte completo a quem a usa. O texto integral está no arquivo LICENSE.
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  2
                </span>
                Uso autorizado
              </h4>
              <p className="pl-7">
                Este software serve somente para estudo pessoal, pesquisa de código, discussão de princípios de segurança e validação técnica em um ambiente local isolado montado por você, em atividades não ofensivas e não destrutivas. Fora dos casos expressamente permitidos neste item, você não pode usar o software para outra finalidade.
              </p>
            </section>

            <section className="space-y-2">
              <h4 className="flex items-center gap-2 font-medium text-destructive">
                <span className="flex size-5 items-center justify-center rounded-md bg-destructive/10 text-xs font-semibold text-destructive">
                  3
                </span>
                <AlertTriangle className="size-4" />
                Condutas proibidas
              </h4>
              <ul className="ml-7 list-decimal space-y-1.5 rounded-lg border border-destructive/20 bg-destructive/5 p-3 pl-8 text-foreground/80 marker:text-destructive/70">
                <li>É proibido varrer, sondar, explorar ou atacar qualquer site, serviço online ou sistema em rede de terceiros ou de outra pessoa (com ou sem autorização, mesmo que o ativo seja seu);</li>
                <li>É proibido usar o software em testes de invasão reais, confrontos de ataque e defesa, exercícios red/blue team ou ambientes de produção;</li>
                <li>É proibido usar o software para invasão, roubo de dados, extorsão, negação de serviço (DoS/DDoS) ou qualquer atividade destrutiva ou criminosa;</li>
                <li>É proibido remover, alterar ou contornar avisos de autoria, licença ou segurança do software e das suas saídas;</li>
                <li>É proibido praticar qualquer ato contrário às leis e normas do seu país ou região.</li>
              </ul>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  4
                </span>
                Propriedade intelectual
              </h4>
              <p className="pl-7">
                Os direitos autorais e demais direitos sobre o software pertencem aos autores e colaboradores do projeto, e são concedidos a você nos limites da AGPL-3.0. Estes termos não concedem, de forma expressa ou implícita, nenhum direito além dos previstos nessa licença.
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  5
                </span>
                Dados e privacidade
              </h4>
              <p className="pl-7">
                Este software é de código aberto e instalado por você. Os autores não operam serviço centralizado nem coletam ou enviam seus dados de uso. Você controla todos os dados gerados, tratados ou acessados durante o uso e responde pela legalidade e segurança deles, inclusive pelas consequências de um tratamento inadequado.
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  6
                </span>
                Conformidade e responsabilidade legal
              </h4>
              <p className="pl-7">
                Cabe a você cumprir todas as leis do seu país ou região sobre segurança cibernética, segurança de dados,
                proteção de dados pessoais e crimes informáticos (no Brasil, por exemplo, o Marco Civil da Internet, a
                LGPD e o Código Penal).
                <span className="font-medium text-foreground">
                  {" "}
                  A responsabilidade por violar essas leis ou estes termos é exclusivamente sua, sem vínculo com os
                  autores e colaboradores do software.
                </span>
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  7
                </span>
                Isenção e limitação de responsabilidade
              </h4>
              <p className="pl-7">
                O software é fornecido "no estado em que se encontra" e "conforme disponível", sem garantia expressa ou implícita, incluindo comercialização, adequação a um fim específico, exatidão e não violação de direitos. No limite permitido pela lei, os autores e colaboradores não respondem por danos diretos, indiretos, incidentais, especiais ou consequentes do uso ou da impossibilidade de uso, como perda de dados, dano a sistemas, interrupção de negócios, lucros cessantes ou disputas judiciais.
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted text-xs font-semibold text-muted-foreground">
                  8
                </span>
                Alterações e interpretação
              </h4>
              <p className="pl-7">
                Os autores podem atualizar estes termos conforme a lei ou a evolução do projeto. A nova versão é publicada junto com o projeto e vale a partir da publicação; continuar usando o software significa aceitá-la. No limite permitido pela lei, a interpretação final cabe aos autores. A invalidade de um item não afeta os demais.
              </p>
            </section>
          </div>

          <DialogFooter className="mx-0 mb-0 flex-col items-stretch gap-2 rounded-b-xl px-6 sm:flex-row sm:items-center sm:justify-between">
            <p className="text-xs text-muted-foreground">
              {readToEnd ? "Você chegou ao fim dos termos" : "Role até o fim para confirmar"}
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
                Li e aceito todos os termos
              </Button>
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
