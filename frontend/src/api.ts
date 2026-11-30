import createClient from "openapi-fetch";
import type { components, paths } from "./api.gen";
import type {
  Board,
  BoardCut,
  BoardGroup,
  DimensionBasis,
  OptimizeCall,
  OptimizeRequest,
  PriceGap,
  PurchaseLine,
  SucceededRun,
  UserSettings,
} from "./designs/optimize";

declare const brand: unique symbol;
export type Brand<T, B extends string> = T & { readonly [brand]: B };

export type UserId = Brand<string, "UserId">;

export type ClerkUserId = Brand<string, "ClerkUserId">;

export type DesignId = Brand<string, "DesignId">;

export type MaterialId = Brand<string, "MaterialId">;

export type PriceId = Brand<string, "PriceId">;

export type PatternId = Brand<string, "PatternId">;

export type Me = {
  readonly userId: UserId;
  readonly clerkUserId: ClerkUserId;
  readonly displayName: string;
};

export type DesignDocument = components["schemas"]["DesignDocument"];

export type DesignSummary = {
  readonly id: DesignId;
  readonly name: string;
  readonly description: string;
  readonly version: number;
  readonly updatedAt: string;
};

export type Publication =
  | { readonly kind: "unpublished" }
  | { readonly kind: "public"; readonly patternId: PatternId }
  | { readonly kind: "private"; readonly patternId: PatternId };

export type Design = DesignSummary & {
  readonly document: DesignDocument;
  readonly publication: Publication;
};

export type PatternSummary = {
  readonly id: PatternId;
  readonly name: string;
  readonly description: string;
  readonly publisherName: string | null;
  readonly publishedAt: string;
};

export type Pattern = PatternSummary & {
  readonly isPublic: boolean;
  readonly document: components["schemas"]["PatternDocument"];
};

export type MaterialWrite = {
  readonly name: string;
  readonly species?: string | null;
  readonly grade?: string | null;
  readonly nominalThicknessIn: number;
  readonly nominalWidthIn: number;
  readonly actualThicknessIn: number;
  readonly actualWidthIn: number;
  readonly roughThicknessIn: number;
  readonly roughWidthIn: number;
};

export type Material = {
  readonly id: MaterialId;
  readonly name: string;
  readonly species: string | null;
  readonly grade: string | null;
  readonly system: boolean;
  readonly nominalThicknessIn: number;
  readonly nominalWidthIn: number;
  readonly actualThicknessIn: number;
  readonly actualWidthIn: number;
  readonly roughThicknessIn: number;
  readonly roughWidthIn: number;
  readonly updatedAt: string;
};

export type PriceCreate = {
  readonly materialId: MaterialId;
  readonly lengthIn: number;
  readonly priceCents: number;
};

export type Price = {
  readonly id: PriceId;
  readonly materialId: MaterialId;
  readonly lengthIn: number;
  readonly priceCents: number;
  readonly updatedAt: string;
};

export type V1Result<T> =
  | { readonly kind: "ok"; readonly value: T }
  | { readonly kind: "no-token" }
  | { readonly kind: "unauthorized" }
  | { readonly kind: "unreachable" }
  | { readonly kind: "invalid" }
  | { readonly kind: "failed"; readonly status: number; readonly message: string };

export type V1Failure = Exclude<V1Result<unknown>, { readonly kind: "ok" }>;

export type MeResult = V1Result<Me>;

type RequestOptions = { readonly signal?: AbortSignal };

export type V1Client = {
  readonly me: (options?: RequestOptions) => Promise<MeResult>;
  readonly settings: (options?: RequestOptions) => Promise<V1Result<UserSettings>>;
  readonly createDesign: (
    body: { name: string; description?: string; document?: DesignDocument },
    options?: RequestOptions,
  ) => Promise<V1Result<Design>>;
  readonly listDesigns: (options?: RequestOptions) => Promise<V1Result<readonly DesignSummary[]>>;
  readonly getDesign: (id: DesignId, options?: RequestOptions) => Promise<V1Result<Design>>;
  readonly replaceDesign: (
    id: DesignId,
    body: { name: string; description?: string; document: DesignDocument; version: number },
    options?: RequestOptions,
  ) => Promise<V1Result<Design>>;
  readonly deleteDesign: (id: DesignId, options?: RequestOptions) => Promise<V1Result<null>>;
  readonly copyDesign: (id: DesignId, options?: RequestOptions) => Promise<V1Result<Design>>;
  readonly publishDesign: (id: DesignId, options?: RequestOptions) => Promise<V1Result<PatternId>>;
  readonly unpublishDesign: (id: DesignId, options?: RequestOptions) => Promise<V1Result<PatternId>>;
  readonly optimizeDesign: (
    id: DesignId,
    request: OptimizeRequest,
    options?: RequestOptions,
  ) => Promise<OptimizeCall>;
  readonly listPatterns: (options?: RequestOptions) => Promise<V1Result<readonly PatternSummary[]>>;
  readonly getPattern: (id: PatternId, options?: RequestOptions) => Promise<V1Result<Pattern>>;
  readonly addPattern: (id: PatternId, options?: RequestOptions) => Promise<V1Result<Design>>;
  readonly createMaterial: (body: MaterialWrite, options?: RequestOptions) => Promise<V1Result<Material>>;
  readonly listMaterials: (options?: RequestOptions) => Promise<V1Result<readonly Material[]>>;
  readonly replaceMaterial: (
    id: MaterialId,
    body: MaterialWrite,
    options?: RequestOptions,
  ) => Promise<V1Result<Material>>;
  readonly deleteMaterial: (id: MaterialId, options?: RequestOptions) => Promise<V1Result<null>>;
  readonly createPrice: (body: PriceCreate, options?: RequestOptions) => Promise<V1Result<Price>>;
  readonly listPrices: (options?: RequestOptions) => Promise<V1Result<readonly Price[]>>;
  readonly updatePrice: (
    id: PriceId,
    body: { readonly priceCents: number },
    options?: RequestOptions,
  ) => Promise<V1Result<Price>>;
  readonly deletePrice: (id: PriceId, options?: RequestOptions) => Promise<V1Result<null>>;
};

type TokenSource = () => Promise<string | null>;

type Wire = components["schemas"];

type Parsed<T> = { readonly kind: "ok"; readonly value: T } | { readonly kind: "invalid" };

type ClientResult<W, E = Wire["Error"]> = {
  readonly data?: W;
  readonly error?: E;
  readonly response: Response;
};

type Exchange<W, E> = { readonly kind: "response"; readonly result: ClientResult<W, E> } | V1Failure;

export function createV1Client(options: {
  readonly getToken: TokenSource;
  readonly baseUrl?: string;
}): V1Client {
  const http = createClient<paths>({ baseUrl: options.baseUrl });
  return {
    me: ({ signal } = {}) =>
      send(options.getToken, (headers) => http.GET("/v1/me", { signal, headers }), toMe),
    settings: ({ signal } = {}) =>
      send(options.getToken, (headers) => http.GET("/v1/settings", { signal, headers }), toSettings),
    createDesign: (body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.POST("/v1/designs", { body, signal, headers }),
        toDesign,
      ),
    listDesigns: ({ signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/designs", { signal, headers }),
        toDesignList,
      ),
    getDesign: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/designs/{id}", { params: { path: { id } }, signal, headers }),
        toDesign,
      ),
    replaceDesign: (id, body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.PUT("/v1/designs/{id}", { params: { path: { id } }, body, signal, headers }),
        toDesign,
      ),
    deleteDesign: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.DELETE("/v1/designs/{id}", { params: { path: { id } }, signal, headers }),
        () => ({ kind: "invalid" }),
      ),
    copyDesign: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.POST("/v1/designs/{id}/copy", { params: { path: { id } }, signal, headers }),
        toDesign,
      ),
    publishDesign: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.POST("/v1/designs/{id}/publish", { params: { path: { id } }, signal, headers }),
        toPublishedPattern,
      ),
    unpublishDesign: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.POST("/v1/designs/{id}/unpublish", { params: { path: { id } }, signal, headers }),
        toPublishedPattern,
      ),
    optimizeDesign: async (id, request, { signal } = {}) => {
      const sent = await exchange<Wire["SucceededOptimizationRun"], unknown>(options.getToken, (headers) =>
        http.POST("/v1/designs/{id}/optimize", {
          params: { path: { id } },
          body: optimizeBody(request),
          signal,
          headers,
        }),
      );
      if (sent.kind !== "response") {
        return sent;
      }
      return toOptimizeCall(sent.result);
    },
    listPatterns: ({ signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/patterns", { signal, headers }),
        toPatternList,
      ),
    getPattern: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/patterns/{id}", { params: { path: { id } }, signal, headers }),
        toPattern,
      ),
    addPattern: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.POST("/v1/patterns/{id}/add", { params: { path: { id } }, signal, headers }),
        toDesign,
      ),
    createMaterial: (body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.POST("/v1/materials", { body, signal, headers }),
        toMaterial,
      ),
    listMaterials: ({ signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/materials", { signal, headers }),
        toMaterialList,
      ),
    replaceMaterial: (id, body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.PUT("/v1/materials/{id}", { params: { path: { id } }, body, signal, headers }),
        toMaterial,
      ),
    deleteMaterial: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) =>
          http.DELETE("/v1/materials/{id}", { params: { path: { id } }, signal, headers }),
        () => ({ kind: "invalid" }),
      ),
    createPrice: (body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.POST("/v1/prices", { body, signal, headers }),
        toPrice,
      ),
    listPrices: ({ signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.GET("/v1/prices", { signal, headers }),
        toPriceList,
      ),
    updatePrice: (id, body, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.PUT("/v1/prices/{id}", { params: { path: { id } }, body, signal, headers }),
        toPrice,
      ),
    deletePrice: (id, { signal } = {}) =>
      send(
        options.getToken,
        (headers) => http.DELETE("/v1/prices/{id}", { params: { path: { id } }, signal, headers }),
        () => ({ kind: "invalid" }),
      ),
  };
}

async function send<W, T>(
  getToken: TokenSource,
  request: (headers: { Authorization: string }) => Promise<ClientResult<W>>,
  toValue: (wire: W) => Parsed<T>,
): Promise<V1Result<T>> {
  const sent = await exchange(getToken, request);
  if (sent.kind !== "response") {
    return sent;
  }
  const result = sent.result;
  if (result.response.status === 204) {
    return { kind: "ok", value: null as T };
  }
  if (result.data !== undefined) {
    return toValue(result.data);
  }
  return {
    kind: "failed",
    status: result.response.status,
    message: errorMessage(result.error),
  };
}

/** Adds the session token and maps a missing token, a thrown fetch, and a 401 to a failure. */
async function exchange<W, E>(
  getToken: TokenSource,
  request: (headers: { Authorization: string }) => Promise<ClientResult<W, E>>,
): Promise<Exchange<W, E>> {
  const token = await getToken();
  if (token === null) {
    return { kind: "no-token" };
  }

  let result: ClientResult<W, E>;
  try {
    result = await request({ Authorization: `Bearer ${token}` });
  } catch (error: unknown) {
    if (isAbortError(error)) {
      throw error;
    }
    if (error instanceof SyntaxError) {
      return { kind: "invalid" };
    }
    return { kind: "unreachable" };
  }

  if (result.response.status === 401) {
    return { kind: "unauthorized" };
  }
  return { kind: "response", result };
}

export function isNotFound(result: V1Failure): boolean {
  return result.kind === "failed" && result.status === 404;
}

/** A design PUT with an old version gets 409 and does not change the row. */
export function isStaleVersion(result: V1Failure): boolean {
  return result.kind === "failed" && result.status === 409 && result.message === "stale version";
}

function toDesign(wire: Wire["Design"]): Parsed<Design> {
  const summary = toSummary(wire);
  const publication = toPublication(wire.publication);
  if (summary.kind !== "ok" || wire.document === undefined || publication.kind !== "ok") {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: { ...summary.value, document: wire.document, publication: publication.value },
  };
}

function toPublication(wire: Wire["Design"]["publication"] | undefined): Parsed<Publication> {
  if (wire === null) {
    return { kind: "ok", value: { kind: "unpublished" } };
  }
  const patternId = text(wire?.patternId);
  if (patternId === null || typeof wire?.isPublic !== "boolean") {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: { kind: wire.isPublic ? "public" : "private", patternId: patternId as PatternId },
  };
}

function toPublishedPattern(wire: Wire["PublishedPattern"]): Parsed<PatternId> {
  const id = text(wire.id);
  if (id === null) {
    return { kind: "invalid" };
  }
  return { kind: "ok", value: id as PatternId };
}

function toDesignList(wire: readonly Wire["DesignSummary"][]): Parsed<readonly DesignSummary[]> {
  const values: DesignSummary[] = [];
  for (const item of wire) {
    const summary = toSummary(item);
    if (summary.kind !== "ok") {
      return summary;
    }
    values.push(summary.value);
  }
  return { kind: "ok", value: values };
}

function toSummary(wire: Wire["DesignSummary"]): Parsed<DesignSummary> {
  const id = text(wire.id);
  const name = text(wire.name);
  const updatedAt = text(wire.updatedAt);
  if (
    id === null ||
    name === null ||
    updatedAt === null ||
    typeof wire.description !== "string" ||
    typeof wire.version !== "number"
  ) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: {
      id: id as DesignId,
      name,
      description: wire.description,
      version: wire.version,
      updatedAt,
    },
  };
}

function toPattern(wire: Wire["Pattern"]): Parsed<Pattern> {
  const summary = toPatternSummary(wire);
  if (summary.kind !== "ok" || typeof wire.isPublic !== "boolean" || wire.document === undefined) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: { ...summary.value, isPublic: wire.isPublic, document: wire.document },
  };
}

function toPatternList(wire: readonly Wire["PatternSummary"][]): Parsed<readonly PatternSummary[]> {
  const values: PatternSummary[] = [];
  for (const item of wire) {
    const summary = toPatternSummary(item);
    if (summary.kind !== "ok") {
      return summary;
    }
    values.push(summary.value);
  }
  return { kind: "ok", value: values };
}

function toPatternSummary(wire: Wire["PatternSummary"]): Parsed<PatternSummary> {
  const id = text(wire.id);
  const name = text(wire.name);
  const publishedAt = text(wire.publishedAt);
  const publisherName = wire.publisherName === null ? null : text(wire.publisherName);
  if (
    id === null ||
    name === null ||
    publishedAt === null ||
    (publisherName === null && wire.publisherName !== null) ||
    typeof wire.description !== "string"
  ) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: {
      id: id as PatternId,
      name,
      description: wire.description,
      publisherName,
      publishedAt,
    },
  };
}

function toMaterial(wire: Wire["Material"]): Parsed<Material> {
  const id = text(wire.id);
  const name = text(wire.name);
  const updatedAt = text(wire.updatedAt);
  const species = nullableText(wire.species);
  const grade = nullableText(wire.grade);
  if (
    id === null ||
    name === null ||
    updatedAt === null ||
    species === undefined ||
    grade === undefined ||
    typeof wire.system !== "boolean" ||
    !positiveNumber(wire.nominalThicknessIn) ||
    !positiveNumber(wire.nominalWidthIn) ||
    !positiveNumber(wire.actualThicknessIn) ||
    !positiveNumber(wire.actualWidthIn) ||
    !positiveNumber(wire.roughThicknessIn) ||
    !positiveNumber(wire.roughWidthIn)
  ) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: {
      id: id as MaterialId,
      name,
      species,
      grade,
      system: wire.system,
      nominalThicknessIn: wire.nominalThicknessIn,
      nominalWidthIn: wire.nominalWidthIn,
      actualThicknessIn: wire.actualThicknessIn,
      actualWidthIn: wire.actualWidthIn,
      roughThicknessIn: wire.roughThicknessIn,
      roughWidthIn: wire.roughWidthIn,
      updatedAt,
    },
  };
}

function toPrice(wire: Wire["Price"]): Parsed<Price> {
  const id = text(wire.id);
  const materialId = text(wire.materialId);
  const updatedAt = text(wire.updatedAt);
  if (
    id === null ||
    materialId === null ||
    updatedAt === null ||
    !positiveNumber(wire.lengthIn) ||
    !nonNegativeInteger(wire.priceCents)
  ) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: {
      id: id as PriceId,
      materialId: materialId as MaterialId,
      lengthIn: wire.lengthIn,
      priceCents: wire.priceCents,
      updatedAt,
    },
  };
}

function toPriceList(wire: readonly Wire["Price"][]): Parsed<readonly Price[]> {
  const values: Price[] = [];
  for (const item of wire) {
    const price = toPrice(item);
    if (price.kind !== "ok") {
      return price;
    }
    values.push(price.value);
  }
  return { kind: "ok", value: values };
}

function nonNegativeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0;
}

function toMaterialList(wire: readonly Wire["Material"][]): Parsed<readonly Material[]> {
  const values: Material[] = [];
  for (const item of wire) {
    const material = toMaterial(item);
    if (material.kind !== "ok") {
      return material;
    }
    values.push(material.value);
  }
  return { kind: "ok", value: values };
}

function nullableText(value: unknown): string | null | undefined {
  if (value === null) {
    return null;
  }
  if (typeof value !== "string") {
    return undefined;
  }
  return value;
}

function positiveNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value) && value > 0;
}

function toMe(wire: Wire["Me"]): Parsed<Me> {
  const userId = text(wire.user_id);
  const clerkUserId = text(wire.clerk_user_id);
  const displayName = text(wire.display_name);
  if (userId === null || clerkUserId === null || displayName === null) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: {
      userId: userId as UserId,
      clerkUserId: clerkUserId as ClerkUserId,
      displayName,
    },
  };
}

function toSettings(wire: Wire["UserSettings"]): Parsed<UserSettings> {
  const dimensionBasis = toDimensionBasis(wire.defaultDimensionBasis);
  if (
    typeof wire.defaultUseKerf !== "boolean" ||
    !positiveNumber(wire.defaultKerfIn) ||
    dimensionBasis === null
  ) {
    return { kind: "invalid" };
  }
  return {
    kind: "ok",
    value: { useKerf: wire.defaultUseKerf, kerfInches: wire.defaultKerfIn, dimensionBasis },
  };
}

function toDimensionBasis(value: unknown): DimensionBasis | null {
  return value === "nominal" || value === "actual" ? value : null;
}

function optimizeBody(request: OptimizeRequest): Wire["OptimizeRequest"] {
  if (!request.useKerf) {
    return { useKerf: false, dimensionBasis: request.dimensionBasis };
  }
  return { useKerf: true, kerfInches: request.kerfInches, dimensionBasis: request.dimensionBasis };
}

/**
 * openapi-fetch puts a non-2xx body on error. A stored failed run comes back as 400 empty_design
 * or 422 missing_prices and infeasible. A 400 Error document is a bad overlay.
 */
function toOptimizeCall(result: ClientResult<Wire["SucceededOptimizationRun"], unknown>): OptimizeCall {
  const status = result.response.status;
  const body = result.error;
  if (status === 200) {
    const run = toSucceededRun(result.data);
    return run === null ? { kind: "invalid" } : { kind: "ok", run };
  }
  if (status === 400) {
    if (failedRun(body)?.code === "empty_design") {
      return { kind: "empty-design" };
    }
    if (isErrorDocument(body)) {
      return { kind: "failed", status, message: body.error };
    }
    return { kind: "invalid" };
  }
  if (status === 422) {
    const run = failedRun(body);
    if (run?.code === "missing_prices") {
      const gaps = parseEach(run.detail, toPriceGap);
      return gaps === null || gaps.length === 0 ? { kind: "invalid" } : { kind: "missing-prices", gaps };
    }
    if (run?.code === "infeasible" && run.detail === null) {
      return { kind: "infeasible" };
    }
    return { kind: "invalid" };
  }
  return { kind: "failed", status, message: errorMessage(isErrorDocument(body) ? body : undefined) };
}

function failedRun(body: unknown): { readonly code: unknown; readonly detail: unknown } | null {
  if (!isRecord(body) || body.status !== "failed") {
    return null;
  }
  return { code: body.errorCode, detail: body.errorDetail };
}

function isErrorDocument(body: unknown): body is Wire["Error"] {
  return isRecord(body) && text(body.error) !== null;
}

function toSucceededRun(wire: unknown): SucceededRun | null {
  if (
    !isRecord(wire) ||
    wire.status !== "succeeded" ||
    !nonNegativeInteger(wire.totalCostCents) ||
    !isRecord(wire.result)
  ) {
    return null;
  }
  const purchases = parseEach(wire.result.purchases, toPurchaseLine);
  const groups = parseEach(wire.result.groups, toBoardGroup);
  if (purchases === null || groups === null) {
    return null;
  }
  return { totalCostCents: wire.totalCostCents, purchases, groups };
}

function toPurchaseLine(wire: unknown): PurchaseLine | null {
  if (!isRecord(wire)) {
    return null;
  }
  const materialId = text(wire.materialId);
  if (
    materialId === null ||
    !nonNegativeNumber(wire.lengthIn) ||
    !positiveInteger(wire.count) ||
    !nonNegativeInteger(wire.unitCents) ||
    !nonNegativeInteger(wire.lineCents)
  ) {
    return null;
  }
  return {
    materialId: materialId as MaterialId,
    lengthIn: wire.lengthIn,
    count: wire.count,
    unitCents: wire.unitCents,
    lineCents: wire.lineCents,
  };
}

function toBoardGroup(wire: unknown): BoardGroup | null {
  if (!isRecord(wire)) {
    return null;
  }
  const section = text(wire.section);
  const boards = parseEach(wire.boards, toBoard);
  if (section === null || !nonNegativeNumber(wire.wasteIn) || boards === null) {
    return null;
  }
  return { section, wasteIn: wire.wasteIn, boards };
}

function toBoard(wire: unknown): Board | null {
  if (!isRecord(wire)) {
    return null;
  }
  const materialId = text(wire.materialId);
  const cuts = parseEach(wire.cuts, toBoardCut);
  if (
    materialId === null ||
    !nonNegativeNumber(wire.lengthIn) ||
    !positiveInteger(wire.count) ||
    !nonNegativeNumber(wire.leftoverIn) ||
    typeof wire.kept !== "boolean" ||
    cuts === null
  ) {
    return null;
  }
  return {
    materialId: materialId as MaterialId,
    lengthIn: wire.lengthIn,
    count: wire.count,
    leftoverIn: wire.leftoverIn,
    kept: wire.kept,
    cuts,
  };
}

function toBoardCut(wire: unknown): BoardCut | null {
  if (!isRecord(wire)) {
    return null;
  }
  const pieceId = text(wire.pieceId);
  if (
    pieceId === null ||
    !nonNegativeInteger(wire.index) ||
    !positiveInteger(wire.of) ||
    wire.index >= wire.of ||
    !nonNegativeNumber(wire.spanIn)
  ) {
    return null;
  }
  return { pieceId, index: wire.index, of: wire.of, spanIn: wire.spanIn };
}

function toPriceGap(wire: unknown): PriceGap | null {
  if (!isRecord(wire)) {
    return null;
  }
  const materialId = text(wire.materialId);
  if (materialId === null || !nonNegativeNumber(wire.lengthIn)) {
    return null;
  }
  return { materialId: materialId as MaterialId, lengthIn: wire.lengthIn };
}

/** Returns null when the value is not an array or any item fails to parse. */
function parseEach<T>(value: unknown, parse: (item: unknown) => T | null): T[] | null {
  if (!Array.isArray(value)) {
    return null;
  }
  const values: T[] = [];
  for (const item of value) {
    const parsed = parse(item);
    if (parsed === null) {
      return null;
    }
    values.push(parsed);
  }
  return values;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function positiveInteger(value: unknown): value is number {
  return nonNegativeInteger(value) && value > 0;
}

function nonNegativeNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value) && value >= 0;
}

function text(value: unknown): string | null {
  if (typeof value !== "string" || value.trim().length === 0) {
    return null;
  }
  return value;
}

function errorMessage(error: Wire["Error"] | undefined): string {
  if (error === undefined || typeof error.error !== "string" || error.error.trim().length === 0) {
    return "The API request failed.";
  }
  return error.error;
}

function isAbortError(error: unknown): boolean {
  return error instanceof Error && error.name === "AbortError";
}
