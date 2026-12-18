import { useCallback, useEffect, useState } from "react";
import { Archive, Bell, Check, Copy, Loader2, X } from "lucide-react";
import {
  fetchAdminAlerts,
  fetchAdminConfig,
  fetchBackupStatus,
  generateBackup,
  updateAdminAlerts,
  updateAdminConfig,
  type AdminAlerts,
  type BackupStatus,
} from "../api/admin";
import type { ServerConfig } from "../types.generated";
import { BottomSheet } from "./BottomSheet";
import { RichTextEditor } from "./RichTextEditor";
import { toast } from "./Toast";
import {
  AdminHead,
  AdmBadge,
  AdmSwitch,
  OwnerBadge,
  copyText,
  formatBytes,
  formatDateTime,
} from "./adminShared";

/* Configurações do Painel Admin, fiel ao mock aprovado: Sistema,
 * Legendas globais (editor rico), PostBuilder fixo (chave +
 * payload JSON em janela), Alertas no meu privado e Backup em
 * camadas. Switches só dão toast local — nada de PUT automático;
 * salvar é pelo botão de cada card (PUT só owner; admin comum vê
 * o selo e os controles desabilitados). */

const DEFAULT_ALERTS: AdminAlerts = {
  enabledErrosSeguidos: true,
  enabledBotRemovido: true,
  enabledDeadLetter: true,
  enabledCanalParado: false,
  enabledBroadcastFalhas: true,
  limiarErros: 5,
  limiarBroadcastFalhas: 10,
  limiarBroadcastPercentual: 20,
  limiarMinutos: 10,
  silencioMinutos: 60,
  resumoDiario: true,
  resumoHorario: "08:00",
};

export function AdminConfig({
  isOwner,
  retentionDays,
  onBack,
  onGoMonitoring,
  onOpenChannel,
}: {
  isOwner: boolean;
  retentionDays?: number;
  onBack: () => void;
  onGoMonitoring: () => void;
  onOpenChannel: (channelId: number) => void;
}) {
  const [config, setConfig] = useState<ServerConfig | null>(null);
  const [configError, setConfigError] = useState("");
  const [sys, setSys] = useState({ maintence: false, forceJoin: false, logsEnabled: true, retention: "30" });
  const [caption, setCaption] = useState("");
  const [newPack, setNewPack] = useState("");
  const [pbEnabled, setPbEnabled] = useState(false);
  const [pbKey, setPbKey] = useState("");
  const [pbPayload, setPbPayload] = useState("");
  const [payloadOpen, setPayloadOpen] = useState(false);
  const [alerts, setAlerts] = useState<AdminAlerts>(DEFAULT_ALERTS);
  // Sem o GET inicial dos alertas não dá para salvar: o formulário
  // estaria com os padrões e o PUT resetaria a configuração
  // customizada do owner sem ele perceber.
  const [alertsLoaded, setAlertsLoaded] = useState(false);
  const [alertsError, setAlertsError] = useState("");
  const [silenceHours, setSilenceHours] = useState("1");
  const [backup, setBackup] = useState<BackupStatus | null>(null);
  const [backupBusy, setBackupBusy] = useState(false);
  const [saving, setSaving] = useState("");

  const loadAlerts = useCallback(async (alive: () => boolean = () => true) => {
    try {
      const data = await fetchAdminAlerts();
      if (!alive()) return;
      setAlerts(normalizeAlerts(data));
      setSilenceHours(String(Math.max(1, Math.round((data.silencioMinutos || 60) / 60))));
      setAlertsLoaded(true);
      setAlertsError("");
    } catch (err) {
      if (!alive()) return;
      setAlertsLoaded(false);
      setAlertsError(
        err instanceof Error ? err.message : "Erro ao carregar os alertas",
      );
    }
  }, []);

  useEffect(() => {
    let alive = true;
    fetchAdminConfig()
      .then((data) => {
        if (!alive) return;
        setConfig(data);
        setSys({
          maintence: Boolean(data.maintence),
          forceJoin: Boolean(data.forceJoin),
          logsEnabled: Boolean(data.logsEnabled),
          retention: String(data.logRetentionDays || 30),
        });
        setCaption(data.globalDefaultCaption || "");
        setNewPack(data.globalNewPackCaption || "");
        setPbEnabled(Boolean(data.fixedPostBuilderEnabled));
        setPbKey(data.fixedPostBuilderKey || "");
        setPbPayload(formatJson(data.fixedPostBuilderPayload || ""));
      })
      .catch((err) => {
        if (alive) setConfigError(err instanceof Error ? err.message : "Erro ao carregar as configurações");
      });
    void loadAlerts(() => alive);
    fetchBackupStatus()
      .then((data) => {
        if (alive) setBackup(data);
      })
      .catch(() => {
        // Status é complementar.
      });
    return () => {
      alive = false;
    };
  }, [loadAlerts]);

  const toggle = (key: keyof typeof sys, label: string) => (value: boolean) => {
    setSys((prev) => ({ ...prev, [key]: value }));
    toast.success(`${label} ${value ? "ativado" : "desativado"}.`);
  };

  const alertToggle = (key: keyof AdminAlerts, label: string) => (value: boolean) => {
    setAlerts((prev) => ({ ...prev, [key]: value }));
    toast.success(`${label} ${value ? "ativado" : "desativado"}.`);
  };

  const saveConfig = async (label: string) => {
    if (!isOwner || saving) return;
    setSaving(label);
    try {
      const saved = await updateAdminConfig({
        maintence: sys.maintence,
        forceJoin: sys.forceJoin,
        globalDefaultCaption: caption,
        globalNewPackCaption: newPack,
        fixedPostBuilderEnabled: pbEnabled,
        fixedPostBuilderKey: pbKey.trim(),
        fixedPostBuilderPayload: pbPayload,
        logRetentionDays: parseInt(sys.retention, 10) || 30,
        logsEnabled: sys.logsEnabled,
      });
      setConfig(saved);
      toast.success(`${label} salvo.`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao salvar as configurações");
    } finally {
      setSaving("");
    }
  };

  const saveAlerts = async () => {
    if (!isOwner || saving) return;
    if (!alertsLoaded) {
      toast.error(
        "Não carreguei os alertas atuais — salvar agora resetaria sua configuração. Tente recarregar os alertas.",
      );
      return;
    }
    setSaving("Alertas");
    try {
      const saved = await updateAdminAlerts({
        ...alerts,
        limiarErros: clamp(alerts.limiarErros, 2, 50),
        limiarBroadcastFalhas: clamp(alerts.limiarBroadcastFalhas, 1, 100_000),
        limiarBroadcastPercentual: clamp(alerts.limiarBroadcastPercentual, 1, 100),
        limiarMinutos: clamp(alerts.limiarMinutos, 1, 120),
        silencioMinutos: clamp((parseInt(silenceHours, 10) || 0) * 60, 0, 24 * 60),
        resumoHorario: alerts.resumoHorario || "08:00",
      });
      setAlerts(normalizeAlerts(saved));
      toast.success("Alertas salvo.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao salvar os alertas");
    } finally {
      setSaving("");
    }
  };

  const runBackup = async () => {
    if (!isOwner || backupBusy) return;
    setBackupBusy(true);
    try {
      const result = await generateBackup();
      setBackup({ lastBackupAt: result.createdAt || new Date().toISOString(), lastSizeBytes: result.sizeBytes });
      toast.success(`Backup essencial gerado (${formatBytes(result.sizeBytes)}).`);
      if (result.url) {
        const link = document.createElement("a");
        link.href = result.url;
        link.download = result.filename || "backup-legendasbot.json";
        link.rel = "noopener";
        document.body.appendChild(link);
        link.click();
        link.remove();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao gerar o backup");
    } finally {
      setBackupBusy(false);
    }
  };

  const saveBtn = (label: string, onSave: () => void, blocked = false) => (
    <button
      type="button"
      className="adm-btn"
      style={{ marginTop: 14 }}
      disabled={!isOwner || blocked || saving === label}
      onClick={onSave}
      aria-label={isOwner ? `Salvar ${label}` : `Salvar ${label} (só owner)`}
    >
      <Check size={17} /> {saving === label ? "Salvando…" : "Salvar"} {!isOwner && <OwnerBadge />}
    </button>
  );

  const limiar = alerts.limiarErros || 5;
  const janela = alerts.limiarMinutos || 10;
  const retention = retentionDays ?? (parseInt(sys.retention, 10) || 30);

  return (
    <section aria-label="Configurações do admin" className="adm-sec">
      <AdminHead title="Configurações" sub="Vale para o bot inteiro, não só um canal." onBack={onBack} />
      {configError && <p className="adm-error-box">{configError}</p>}
      {!config && !configError && (
        <div className="adm-empty">
          <Loader2 size={26} className="adm-spin" style={{ margin: "0 auto" }} aria-hidden />
          <p className="adm-empty-text">Carregando configurações…</p>
        </div>
      )}

      <div className="adm-card">
        <p className="adm-label">Sistema</p>
        <div className="adm-stack">
          <AdmSwitch
            label="Modo manutenção"
            desc="Pausa a edição de posts em todos os canais."
            checked={sys.maintence}
            onChange={toggle("maintence", "Modo manutenção")}
            disabled={!isOwner}
          />
          <AdmSwitch
            label="Force Join"
            desc="Exige entrar no canal oficial para usar o bot."
            checked={sys.forceJoin}
            onChange={toggle("forceJoin", "Force Join")}
            disabled={!isOwner}
          />
          <AdmSwitch
            label="Registro de logs"
            desc="Grava posts, erros e ações admin nos logs."
            checked={sys.logsEnabled}
            onChange={toggle("logsEnabled", "Registro de logs")}
            disabled={!isOwner}
          />
        </div>
        <div className="adm-field" style={{ marginTop: 14 }}>
          <p className="adm-label">Retenção de logs (dias)</p>
          <input
            className="adm-input"
            type="number"
            min="1"
            max="365"
            value={sys.retention}
            disabled={!isOwner}
            onChange={(e) => setSys((prev) => ({ ...prev, retention: e.target.value }))}
            aria-label="Retenção de logs em dias"
            inputMode="numeric"
          />
        </div>
        {saveBtn("Sistema", () => void saveConfig("Sistema"))}
      </div>

      <div className="adm-card">
        <p className="adm-label">Legendas globais</p>
        <p className="adm-hint" style={{ marginTop: 0, marginBottom: 12 }}>
          Usadas quando o canal não tem legenda própria configurada.
        </p>
        <p className="adm-label">Legenda padrão global</p>
        <RichTextEditor
          key={`caption-${config?.id ?? "loading"}`}
          value={caption}
          onChange={setCaption}
          rows={4}
          ariaLabel="Legenda padrão global"
        />
        <p className="adm-label" style={{ marginTop: 16 }}>
          New Pack global
        </p>
        <RichTextEditor
          key={`newpack-${config?.id ?? "loading"}`}
          value={newPack}
          onChange={setNewPack}
          rows={4}
          ariaLabel="New Pack global"
        />
        {saveBtn("Legendas globais", () => void saveConfig("Legendas globais"))}
      </div>

      <div className="adm-card">
        <p className="adm-label">PostBuilder fixo</p>
        <AdmSwitch
          label="Ativar PostBuilder fixo"
          desc="Post pronto acionado por código, sem montar na hora."
          checked={pbEnabled}
          disabled={!isOwner}
          onChange={(value) => {
            setPbEnabled(value);
            toast.success(`PostBuilder fixo ${value ? "ativado" : "desativado"}.`);
          }}
        />
        <div className="adm-field" style={{ marginTop: 14 }}>
          <p className="adm-label">Chave</p>
          <div className="flex items-center gap-2">
            <input
              className="adm-input"
              value={pbKey}
              disabled={!isOwner}
              onChange={(e) => setPbKey(e.target.value)}
              aria-label="Chave do PostBuilder"
              autoComplete="off"
              autoCapitalize="none"
            />
            <button
              type="button"
              className="adm-btn-soft"
              style={{ width: "auto", padding: "0 18px" }}
              onClick={() => void copyText(pbKey, "Chave copiada")}
            >
              <Copy size={16} /> Copiar
            </button>
          </div>
        </div>
        <button type="button" className="adm-btn-soft" onClick={() => setPayloadOpen(true)}>
          Ver payload JSON
        </button>
        <p className="adm-hint">
          Como usar:{" "}
          <button
            type="button"
            className="font-extrabold text-[var(--accent)]"
            onClick={() => void copyText(`@FreddyCaptionBot pb ${pbKey}`, "Comando copiado")}
          >
            @FreddyCaptionBot pb {pbKey || "…"}
          </button>
        </p>
        {saveBtn("PostBuilder", () => void saveConfig("PostBuilder"))}
      </div>

      <div className="adm-card">
        <div className="adm-row">
          <span className="adm-menu-icon" aria-hidden>
            <Bell size={20} />
          </span>
          <span className="adm-row-main">
            <span className="adm-menu-title">
              Alertas no meu privado <OwnerBadge />
            </span>
            <span className="adm-menu-desc">
              Anomalia de canal chega no seu privado. Um alerta por problema, sem spam.
            </span>
          </span>
        </div>
        {alertsError && (
          <>
            <p className="adm-error-box" style={{ marginTop: 14 }}>
              Não consegui carregar os alertas atuais ({alertsError}). Editar e salvar fica
              bloqueado para não resetar sua configuração com os padrões.
            </p>
            <button
              type="button"
              className="adm-btn-soft"
              style={{ marginTop: 10 }}
              onClick={() => void loadAlerts()}
            >
              Tentar carregar os alertas de novo
            </button>
          </>
        )}
        <div className="adm-stack" style={{ marginTop: 14 }}>
          <AdmSwitch
            label="Erros seguidos no canal"
            desc="Mesmo canal falhando várias vezes seguidas."
            checked={alerts.enabledErrosSeguidos}
            onChange={alertToggle("enabledErrosSeguidos", "Alerta de erros seguidos")}
            disabled={!isOwner || !alertsLoaded}
          />
          <AdmSwitch
            label="Bot removido ou sem admin"
            desc="O bot saiu do canal ou perdeu o admin."
            checked={alerts.enabledBotRemovido}
            onChange={alertToggle("enabledBotRemovido", "Alerta de bot removido")}
            disabled={!isOwner || !alertsLoaded}
          />
          <AdmSwitch
            label="Dead-letter nova"
            desc="Envio que morreu na fila e precisa de decisão."
            checked={alerts.enabledDeadLetter}
            onChange={alertToggle("enabledDeadLetter", "Alerta de dead-letter")}
            disabled={!isOwner || !alertsLoaded}
          />
          <AdmSwitch
            label="Canal parado há 48h"
            desc="Canal que postava e ficou 48h sem processar post."
            checked={alerts.enabledCanalParado}
            onChange={alertToggle("enabledCanalParado", "Alerta de canal parado")}
            disabled={!isOwner || !alertsLoaded}
          />
          <AdmSwitch
            label="Broadcast com muitas falhas"
            desc={`Alerta quando as falhas finais chegam a ${alerts.limiarBroadcastFalhas || 10} e a ${alerts.limiarBroadcastPercentual || 20}% dos concluídos.`}
            checked={alerts.enabledBroadcastFalhas}
            onChange={alertToggle("enabledBroadcastFalhas", "Alerta de broadcast")}
            disabled={!isOwner || !alertsLoaded}
          />
        </div>
        <div className="adm-grid2" style={{ marginTop: 14 }}>
          <div>
            <p className="adm-label">Limiar broadcast: falhas</p>
            <input
              className="adm-input"
              type="number"
              min="1"
              max="100000"
              value={alerts.limiarBroadcastFalhas}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) =>
                setAlerts((prev) => ({ ...prev, limiarBroadcastFalhas: Number(e.target.value) }))
              }
              aria-label="Limiar de falhas de broadcast"
              inputMode="numeric"
            />
          </div>
          <div>
            <p className="adm-label">Limiar broadcast (%)</p>
            <input
              className="adm-input"
              type="number"
              min="1"
              max="100"
              value={alerts.limiarBroadcastPercentual}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) =>
                setAlerts((prev) => ({
                  ...prev,
                  limiarBroadcastPercentual: Number(e.target.value),
                }))
              }
              aria-label="Limiar percentual de falhas de broadcast"
              inputMode="numeric"
            />
          </div>
        </div>
        <div className="adm-grid2" style={{ marginTop: 14 }}>
          <div>
            <p className="adm-label">Limiar: erros</p>
            <input
              className="adm-input"
              type="number"
              min="2"
              max="50"
              value={alerts.limiarErros}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) => setAlerts((prev) => ({ ...prev, limiarErros: Number(e.target.value) }))}
              aria-label="Limiar de erros seguidos"
              inputMode="numeric"
            />
          </div>
          <div>
            <p className="adm-label">Janela (min)</p>
            <input
              className="adm-input"
              type="number"
              min="1"
              max="120"
              value={alerts.limiarMinutos}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) => setAlerts((prev) => ({ ...prev, limiarMinutos: Number(e.target.value) }))}
              aria-label="Janela do limiar em minutos"
              inputMode="numeric"
            />
          </div>
        </div>
        <div className="adm-stack" style={{ marginTop: 14 }}>
          <AdmSwitch
            label="Silêncio por canal"
            desc={`Depois de alertar, espera ${silenceHours || "1"}h para repetir do mesmo canal. Se continuar, manda um “continua falhando” com a contagem atualizada.`}
            checked={Number(silenceHours) > 0}
            disabled={!isOwner || !alertsLoaded}
            onChange={(value) => {
              setSilenceHours(value ? "1" : "0");
              toast.success(`Silêncio por canal ${value ? "ativado" : "desativado"}.`);
            }}
          />
          <AdmSwitch
            label="Resumo diário de manhã"
            desc={`Posts, erros e canais novos do dia anterior, às ${alerts.resumoHorario || "08:00"}.`}
            checked={alerts.resumoDiario}
            onChange={alertToggle("resumoDiario", "Resumo diário")}
            disabled={!isOwner || !alertsLoaded}
          />
        </div>
        <div className="adm-grid2" style={{ marginTop: 14 }}>
          <div>
            <p className="adm-label">Silêncio (horas)</p>
            <input
              className="adm-input"
              type="number"
              min="1"
              max="24"
              value={silenceHours}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) => setSilenceHours(e.target.value)}
              aria-label="Silêncio por canal em horas"
              inputMode="numeric"
            />
          </div>
          <div>
            <p className="adm-label">Resumo diário às</p>
            <input
              className="adm-input"
              type="time"
              value={alerts.resumoHorario}
              disabled={!isOwner || !alertsLoaded}
              onChange={(e) => setAlerts((prev) => ({ ...prev, resumoHorario: e.target.value }))}
              aria-label="Horário do resumo diário"
            />
          </div>
        </div>
        <p className="adm-label" style={{ marginTop: 16 }}>
          Como chega no seu privado
        </p>
        <div className="adm-tg">
          <div className="adm-tg-bubble">
            <p className="adm-tg-title">⚠️ Canal com erros seguidos</p>
            <p className="adm-tg-line">
              Filmes &amp; Séries HD — {limiar} falhas em {janela} min
            </p>
            <p className="adm-tg-line">Último erro: bot sem permissão para editar mensagens</p>
            <div className="adm-tg-btns">
              <button type="button" className="adm-tg-btn" onClick={onGoMonitoring}>
                Ver logs
              </button>
              <button type="button" className="adm-tg-btn" onClick={() => onOpenChannel(-1001111111111)}>
                Abrir canal
              </button>
            </div>
          </div>
        </div>
        {saveBtn("Alertas", () => void saveAlerts(), !alertsLoaded)}
      </div>

      <div className="adm-card">
        <div className="adm-row">
          <span className="adm-menu-icon" aria-hidden>
            <Archive size={20} />
          </span>
          <span className="adm-row-main">
            <span className="adm-menu-title">
              Backup <OwnerBadge />
            </span>
            <span className="adm-menu-desc">Pacote essencial leve, pronto para importar em qualquer lugar.</span>
          </span>
        </div>
        <div className="adm-backup-size" style={{ marginTop: 14 }}>
          <span className="adm-backup-num">
            {backup?.lastSizeBytes ? `≈ ${formatBytes(backup.lastSizeBytes)}` : "≈ 2,4 MB"}
          </span>
          <AdmBadge kind="ok">importação leve</AdmBadge>
        </div>
        <p className="adm-hint">
          Com os eventos brutos de canal, o pacote passaria de 180 MB — é esse peso que trava a importação.
        </p>
        <p className="adm-label" style={{ marginTop: 16 }}>
          Entra no pacote essencial
        </p>
        <ul className="adm-list adm-list-in">
          {[
            "Usuários e canais",
            "Templates e configurações",
            "Auditoria — quem fez o quê no admin",
            "Resumo diário — posts e erros por dia",
            "Retrato das dead-letters pendentes",
          ].map((text) => (
            <li key={text} className="adm-list-item">
              <span className="adm-list-ic" aria-hidden>
                <Check size={13} />
              </span>
              <span>{text}</span>
            </li>
          ))}
        </ul>
        <p className="adm-label" style={{ marginTop: 16 }}>
          Fica fora
        </p>
        <ul className="adm-list adm-list-out">
          {[
            `Eventos brutos de canal — histórico recente, com retenção de ${retention} dias. Se precisar, vai num arquivo separado e opcional.`,
            "Métricas vivas do Prometheus — número do processo, recomeça quando o bot sobe.",
          ].map((text) => (
            <li key={text} className="adm-list-item">
              <span className="adm-list-ic" aria-hidden>
                <X size={13} />
              </span>
              <span>{text}</span>
            </li>
          ))}
        </ul>
        <div className="adm-kv" style={{ marginTop: 14 }}>
          <span className="adm-kv-k">Último backup</span>
          <span className="adm-kv-v">
            {backup?.lastBackupAt
              ? `${formatDateTime(backup.lastBackupAt)} · ${formatBytes(backup.lastSizeBytes)}`
              : "Nenhum ainda"}
          </span>
        </div>
        <button
          type="button"
          className="adm-btn"
          style={{ marginTop: 14 }}
          disabled={!isOwner || backupBusy}
          onClick={() => void runBackup()}
          aria-label={isOwner ? "Gerar backup essencial" : "Gerar backup essencial (só owner)"}
        >
          <span className={backupBusy ? "adm-spin" : ""} style={{ display: "flex" }} aria-hidden>
            <Archive size={17} />
          </span>
          {backupBusy ? "Gerando backup…" : "Gerar backup essencial"}
          {!isOwner && <OwnerBadge />}
        </button>
        <p className="adm-hint" style={{ textAlign: "center" }}>
          Só o essencial: importa sem brigar com limite de tamanho.
        </p>
      </div>

      {payloadOpen && (
        <BottomSheet
          ariaLabel="Payload do PostBuilder"
          title="Payload JSON"
          subtitle="Estrutura do post fixo acionado pela chave."
          onClose={() => setPayloadOpen(false)}
          footer={
            <div className="adm-grid2">
              <button
                type="button"
                className="adm-btn-soft"
                onClick={() => void copyText(pbPayload, "Payload copiado")}
              >
                <Copy size={17} /> Copiar payload
              </button>
              <button
                type="button"
                className="adm-btn"
                disabled={!isOwner}
                onClick={() => {
                  setPayloadOpen(false);
                  void saveConfig("PostBuilder");
                }}
              >
                <Check size={17} /> Salvar {!isOwner && <OwnerBadge />}
              </button>
            </div>
          }
        >
          <textarea
            className="adm-textarea adm-mono"
            rows={14}
            value={pbPayload}
            disabled={!isOwner}
            onChange={(e) => setPbPayload(e.target.value)}
            aria-label="Payload JSON"
            spellCheck={false}
          />
        </BottomSheet>
      )}
    </section>
  );
}

/** 0/ausente nos limiares de broadcast = default do backend
 * (10 falhas / 20%); a tela mostra e salva o valor efetivo. */
function normalizeAlerts(data: AdminAlerts): AdminAlerts {
  return {
    ...DEFAULT_ALERTS,
    ...data,
    limiarBroadcastFalhas: data.limiarBroadcastFalhas || DEFAULT_ALERTS.limiarBroadcastFalhas,
    limiarBroadcastPercentual:
      data.limiarBroadcastPercentual || DEFAULT_ALERTS.limiarBroadcastPercentual,
  };
}

function clamp(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min;
  return Math.min(max, Math.max(min, Math.round(value)));
}

function formatJson(raw: string): string {
  if (!raw.trim()) return "";
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}
