import { isNotFound, type Design, type DesignId, type V1Client, type V1Failure } from "../api";

export type EditorModel =
  | { readonly kind: "ready"; readonly design: Design }
  | { readonly kind: "absent" }
  | V1Failure;

export async function loadEditor(
  api: V1Client,
  designIdParam: string,
  signal: AbortSignal,
): Promise<EditorModel> {
  const trimmed = designIdParam.trim();
  if (trimmed.length === 0) {
    return { kind: "absent" };
  }
  const result = await api.getDesign(trimmed as DesignId, { signal });
  if (result.kind !== "ok") {
    return isNotFound(result) ? { kind: "absent" } : result;
  }
  return { kind: "ready", design: result.value };
}
