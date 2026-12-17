import { apiFetch } from "./client";
import type {
  ButtonCreateRequest,
  UpdateLayoutRequest,
  UserCaptionTemplate,
  UserCaptionTemplateButton,
  UserCaptionTemplateRequest,
} from "../types.generated";

/* Meus Templates: legenda + botões do usuário, acionados com
 * !codigo no início do post em qualquer canal. Cliente fino dos
 * endpoints /api/me/templates que o backend já expõe — o campo
 * reactions do template é morto e não entra na tela (no update,
 * quem chama preserva o valor salvo). */

interface ApiResponse<T> {
  success: boolean;
  message?: string;
  data?: T;
}

function ensureSuccess<T>(res: ApiResponse<T> | null, fallback: string): void {
  if (res && res.success === false) throw new Error(res.message || fallback);
}

export async function fetchTemplates(signal?: AbortSignal): Promise<UserCaptionTemplate[]> {
  const res = (await apiFetch("/api/me/templates", { signal })) as ApiResponse<
    UserCaptionTemplate[]
  > | null;
  ensureSuccess(res, "Erro ao carregar os templates");
  return res?.data ?? [];
}

export async function createTemplate(
  payload: UserCaptionTemplateRequest,
): Promise<UserCaptionTemplate> {
  const res = (await apiFetch("/api/me/templates", {
    method: "POST",
    body: JSON.stringify(payload),
  })) as ApiResponse<UserCaptionTemplate> | null;
  ensureSuccess(res, "Erro ao criar o template");
  if (!res?.data?.id) throw new Error("A API não devolveu o template criado");
  return res.data;
}

export async function updateTemplate(
  id: string,
  payload: UserCaptionTemplateRequest,
): Promise<void> {
  const res = (await apiFetch(`/api/me/templates/${id}`, {
    method: "PUT",
    body: JSON.stringify(payload),
  })) as ApiResponse<unknown> | null;
  ensureSuccess(res, "Erro ao salvar o template");
}

export async function deleteTemplate(id: string): Promise<void> {
  const res = (await apiFetch(`/api/me/templates/${id}`, {
    method: "DELETE",
  })) as ApiResponse<unknown> | null;
  ensureSuccess(res, "Erro ao excluir o template");
}

/** Cria botão no template; a posição final vai no PUT de layout. */
export async function createTemplateButton(
  templateId: string,
  payload: ButtonCreateRequest,
): Promise<UserCaptionTemplateButton> {
  const res = (await apiFetch(`/api/me/templates/${templateId}/buttons`, {
    method: "POST",
    body: JSON.stringify(payload),
  })) as ApiResponse<UserCaptionTemplateButton> | null;
  ensureSuccess(res, "Erro ao criar o botão");
  if (!res?.data?.buttonId) throw new Error("A API não devolveu o botão criado");
  return res.data;
}

export async function updateTemplateButton(
  templateId: string,
  buttonId: string,
  payload: ButtonCreateRequest,
): Promise<void> {
  const res = (await apiFetch(`/api/me/templates/${templateId}/buttons/${buttonId}`, {
    method: "PUT",
    body: JSON.stringify(payload),
  })) as ApiResponse<unknown> | null;
  ensureSuccess(res, "Erro ao atualizar o botão");
}

export async function deleteTemplateButton(
  templateId: string,
  buttonId: string,
): Promise<void> {
  const res = (await apiFetch(`/api/me/templates/${templateId}/buttons/${buttonId}`, {
    method: "DELETE",
  })) as ApiResponse<unknown> | null;
  ensureSuccess(res, "Erro ao excluir o botão");
}

/** Salva as posições x/y exatas da grade (linhas vazias preservam o y). */
export async function updateTemplateLayout(
  templateId: string,
  layout: UpdateLayoutRequest["layout"],
): Promise<void> {
  const res = (await apiFetch(`/api/me/templates/${templateId}/layout`, {
    method: "PUT",
    body: JSON.stringify({ layout }),
  })) as ApiResponse<unknown> | null;
  ensureSuccess(res, "Erro ao salvar as posições dos botões");
}
