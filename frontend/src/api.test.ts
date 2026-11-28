import { afterEach, describe, expect, it, vi } from "vitest";
import { createV1Client, type DesignId } from "./api";

function respond(status: number, body: unknown) {
  const fetchMock = vi.fn(
    async (_request: Request) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return {
    fetchMock,
    client: createV1Client({ getToken: async () => "session-token", baseUrl: "http://localhost" }),
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("createV1Client me", () => {
  it("returns no-token and does not call fetch when Clerk has no token", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const client = createV1Client({ getToken: async () => null, baseUrl: "http://localhost" });

    await expect(client.me()).resolves.toEqual({ kind: "no-token" });
    expect(fetchMock.mock.calls).toEqual([]);
  });

  it("returns unauthorized when the API responds 401", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify({ error: "unauthorized" }), { status: 401 })),
    );
    const client = createV1Client({
      getToken: async () => "session-token",
      baseUrl: "http://localhost",
    });

    await expect(client.me()).resolves.toEqual({ kind: "unauthorized" });
  });
});

describe("createV1Client deleteDesign", () => {
  it("returns ok with a nil value when the API responds 204", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(null, { status: 204 })));
    const client = createV1Client({
      getToken: async () => "session-token",
      baseUrl: "http://localhost",
    });

    await expect(
      client.deleteDesign("00000000-0000-4000-8000-000000000001" as DesignId),
    ).resolves.toEqual({ kind: "ok", value: null });
  });
});

describe("createV1Client getDesign publication", () => {
  const designId = "00000000-0000-4000-8000-000000000001" as DesignId;
  const patternId = "00000000-0000-4000-8000-000000000002";

  function respondWith(publication: unknown) {
    const body = {
      id: designId,
      name: "Shelf",
      description: "",
      version: 1,
      updatedAt: "2026-03-15T18:04:00.000Z",
      document: { schemaVersion: 1, units: "in", pieces: [], connections: [] },
      publication,
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
      ),
    );
    return createV1Client({ getToken: async () => "session-token", baseUrl: "http://localhost" });
  }

  it.each([
    [null, { kind: "unpublished" }],
    [{ patternId, isPublic: true }, { kind: "public", patternId }],
    [{ patternId, isPublic: false }, { kind: "private", patternId }],
  ])("parses %j", async (publication, expected) => {
    const result = await respondWith(publication).getDesign(designId);

    expect(result.kind === "ok" ? result.value.publication : result).toEqual(expected);
  });

  it.each([
    [{ patternId: "  ", isPublic: true }],
    [{ patternId }],
    [undefined],
  ])("returns invalid for %j", async (publication) => {
    await expect(respondWith(publication).getDesign(designId)).resolves.toEqual({ kind: "invalid" });
  });
});

describe("createV1Client settings", () => {
  it("parses the stored defaults", async () => {
    const { client } = respond(200, {
      defaultUseKerf: false,
      defaultKerfIn: 0.0625,
      defaultDimensionBasis: "actual",
    });

    await expect(client.settings()).resolves.toEqual({
      kind: "ok",
      value: { useKerf: false, kerfInches: 0.0625, dimensionBasis: "actual" },
    });
  });

  it.each([
    [{ defaultUseKerf: "false", defaultKerfIn: 0.125, defaultDimensionBasis: "nominal" }],
    [{ defaultUseKerf: true, defaultKerfIn: 0, defaultDimensionBasis: "nominal" }],
    [{ defaultUseKerf: true, defaultKerfIn: 0.125, defaultDimensionBasis: "rough" }],
  ])("returns invalid for %j", async (body) => {
    await expect(respond(200, body).client.settings()).resolves.toEqual({ kind: "invalid" });
  });
});

describe("createV1Client optimizeDesign", () => {
  const designId = "00000000-0000-4000-8000-000000000001" as DesignId;
  const materialId = "00000000-0000-4000-8000-000000000002";
  const meta = {
    id: "00000000-0000-4000-8000-0000000000aa",
    designId,
    createdAt: "2026-01-02T03:04:05Z",
    finishedAt: "2026-01-02T03:04:06Z",
  };
  const failed = (errorCode: string, errorDetail: unknown) => ({
    ...meta,
    status: "failed",
    errorCode,
    errorDetail,
  });
  const succeeded = {
    ...meta,
    status: "succeeded",
    totalCostCents: 800,
    result: {
      purchases: [{ materialId, lengthIn: 96, count: 1, unitCents: 800, lineCents: 800 }],
      groups: [
        {
          section: "1.5x3.5",
          status: "exact",
          costCents: 800,
          wasteIn: 48,
          boards: [
            {
              materialId,
              lengthIn: 96,
              count: 1,
              leftoverIn: 48,
              kept: true,
              cuts: [{ pieceId: "piece-1", index: 0, of: 1, spanIn: 48, jointIn: 0 }],
            },
          ],
        },
      ],
    },
  };

  it.each([
    [{ useKerf: false, dimensionBasis: "nominal" } as const, { useKerf: false, dimensionBasis: "nominal" }],
    [
      { useKerf: true, kerfInches: 0.125, dimensionBasis: "actual" } as const,
      { useKerf: true, kerfInches: 0.125, dimensionBasis: "actual" },
    ],
  ])("posts %j", async (request, body) => {
    const { client, fetchMock } = respond(200, succeeded);

    await client.optimizeDesign(designId, request);

    const sent = fetchMock.mock.calls[0]?.[0];
    expect(sent?.url).toBe(`http://localhost/v1/designs/${designId}/optimize`);
    expect(sent?.method).toBe("POST");
    await expect(sent?.json()).resolves.toStrictEqual(body);
  });

  it("returns the succeeded run on 200", async () => {
    const { client } = respond(200, succeeded);

    await expect(
      client.optimizeDesign(designId, { useKerf: false, dimensionBasis: "nominal" }),
    ).resolves.toEqual({
      kind: "ok",
      run: {
        totalCostCents: 800,
        purchases: [{ materialId, lengthIn: 96, count: 1, unitCents: 800, lineCents: 800 }],
        groups: [
          {
            section: "1.5x3.5",
            wasteIn: 48,
            boards: [
              {
                materialId,
                lengthIn: 96,
                count: 1,
                leftoverIn: 48,
                kept: true,
                cuts: [{ pieceId: "piece-1", index: 0, of: 1, spanIn: 48 }],
              },
            ],
          },
        ],
      },
    });
  });

  it.each<[string, number, unknown, unknown]>([
    ["empty design", 400, failed("empty_design", null), { kind: "empty-design" }],
    ["bad overlay", 400, { error: "bad request" }, { kind: "failed", status: 400, message: "bad request" }],
    ["400 with an unknown shape", 400, { nope: true }, { kind: "invalid" }],
    [
      "missing prices",
      422,
      failed("missing_prices", [{ materialId, lengthIn: 96 }]),
      { kind: "missing-prices", gaps: [{ materialId, lengthIn: 96 }] },
    ],
    ["missing prices with no gaps", 422, failed("missing_prices", []), { kind: "invalid" }],
    ["missing prices with null detail", 422, failed("missing_prices", null), { kind: "invalid" }],
    ["infeasible", 422, failed("infeasible", null), { kind: "infeasible" }],
    ["infeasible with gaps", 422, failed("infeasible", [{ materialId, lengthIn: 96 }]), { kind: "invalid" }],
    ["422 error document", 422, { error: "nope" }, { kind: "invalid" }],
    ["200 with a failed run", 200, failed("infeasible", null), { kind: "invalid" }],
    ["404", 404, { error: "not found" }, { kind: "failed", status: 404, message: "not found" }],
    ["401", 401, { error: "unauthorized" }, { kind: "unauthorized" }],
  ])("maps %s", async (_name, status, body, expected) => {
    const { client } = respond(status, body);

    await expect(
      client.optimizeDesign(designId, { useKerf: false, dimensionBasis: "nominal" }),
    ).resolves.toEqual(expected);
  });

  it("returns no-token and does not call fetch without a token", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const client = createV1Client({ getToken: async () => null, baseUrl: "http://localhost" });

    await expect(
      client.optimizeDesign(designId, { useKerf: false, dimensionBasis: "nominal" }),
    ).resolves.toEqual({ kind: "no-token" });
    expect(fetchMock.mock.calls).toEqual([]);
  });

  it("returns unreachable when fetch throws", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => Promise.reject(new TypeError("network"))));
    const client = createV1Client({ getToken: async () => "session-token", baseUrl: "http://localhost" });

    await expect(
      client.optimizeDesign(designId, { useKerf: false, dimensionBasis: "nominal" }),
    ).resolves.toEqual({ kind: "unreachable" });
  });
});
