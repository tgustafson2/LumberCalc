import { useState, type FormEvent } from "react";
import { Link } from "@tanstack/react-router";
import type { Material, V1Failure } from "../api";
import { mutationView } from "../mutation";
import {
  dimensionBases,
  draftFromSettings,
  optimizeNames,
  requestFromDraft,
  viewFromRun,
  type OptimizeCall,
  type OptimizeRequest,
  type OptimizeView,
  type UserSettings,
} from "./optimize";

type RunActivity = { readonly kind: "idle" } | { readonly kind: "running" };

export function OptimizePanel(props: {
  readonly settings: UserSettings;
  readonly materials: readonly Material[];
  readonly pieces: readonly { readonly id: string; readonly name: string }[];
  readonly run: (
    request: OptimizeRequest,
  ) => Promise<OptimizeCall | { readonly kind: "invalid"; readonly problem: string }>;
  readonly onSessionFailure: (failure: V1Failure) => void;
}) {
  const [seenSettings, setSeenSettings] = useState(props.settings);
  const [draft, setDraft] = useState(() => draftFromSettings(props.settings));
  const [activity, setActivity] = useState<RunActivity>({ kind: "idle" });
  const [view, setView] = useState<OptimizeView>({ kind: "idle" });
  const [problem, setProblem] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  if (seenSettings !== props.settings) {
    setSeenSettings(props.settings);
    setDraft(draftFromSettings(props.settings));
  }

  async function onRun(event: FormEvent) {
    event.preventDefault();
    if (activity.kind === "running") {
      return;
    }
    const parsed = requestFromDraft(draft);
    if (parsed.kind === "invalid") {
      setProblem(parsed.problem);
      return;
    }
    setProblem(null);
    setNotice(null);
    setActivity({ kind: "running" });
    try {
      const result = await props.run(parsed.request);
      if (result.kind === "invalid" && "problem" in result) {
        setProblem(result.problem);
        return;
      }
      if (
        result.kind === "ok" ||
        result.kind === "empty-design" ||
        result.kind === "missing-prices" ||
        result.kind === "infeasible"
      ) {
        setView(viewFromRun(result, optimizeNames(props.materials, props.pieces)));
        return;
      }
      const shown = mutationView(result);
      if (shown.kind === "session") {
        props.onSessionFailure(shown.failure);
        return;
      }
      setNotice(shown.message);
    } finally {
      setActivity({ kind: "idle" });
    }
  }

  return (
    <section>
      <h2>Optimize</h2>
      <form onSubmit={(event) => void onRun(event)}>
        <label>
          <input
            type="checkbox"
            checked={draft.useKerf}
            onChange={(event) => setDraft({ ...draft, useKerf: event.target.checked })}
          />
          Use kerf
        </label>
        <label>
          Kerf width
          <input
            value={draft.kerfText}
            disabled={!draft.useKerf}
            onChange={(event) => setDraft({ ...draft, kerfText: event.target.value })}
          />
        </label>
        <label>
          Dimension basis
          <select
            value={draft.dimensionBasis}
            onChange={(event) => {
              const basis = dimensionBases.find((option) => option.value === event.target.value);
              if (basis !== undefined) {
                setDraft({ ...draft, dimensionBasis: basis.value });
              }
            }}
          >
            {dimensionBases.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" disabled={activity.kind === "running"}>
          Run
        </button>
      </form>
      {problem !== null ? <p>{problem}</p> : null}
      {notice !== null ? <p>{notice}</p> : null}
      <OptimizeResult view={view} />
    </section>
  );
}

function OptimizeResult({ view }: { readonly view: OptimizeView }) {
  switch (view.kind) {
    case "idle":
      return null;
    case "empty-design":
      return <p>Add at least one piece before you optimize.</p>;
    case "infeasible":
      return <p>A piece is longer than every priced board.</p>;
    case "missing-prices":
      return (
        <div>
          <p>These prices are missing.</p>
          <ul>
            {view.gaps.map((gap) => (
              <li key={`${gap.label} ${gap.lengthLabel}`}>
                {gap.label}, {gap.lengthLabel}
              </li>
            ))}
          </ul>
          <Link to="/prices">Add prices</Link>
        </div>
      );
    case "succeeded":
      return (
        <div>
          <p>Total cost {view.totalLabel}</p>
          <table>
            <caption>Boards to buy</caption>
            <thead>
              <tr>
                <th scope="col">Material</th>
                <th scope="col">Length</th>
                <th scope="col">Count</th>
                <th scope="col">Unit price</th>
                <th scope="col">Line price</th>
              </tr>
            </thead>
            <tbody>
              {view.purchases.map((line, index) => (
                <tr key={index}>
                  <th scope="row">{line.label}</th>
                  <td>{line.lengthLabel}</td>
                  <td>{line.count}</td>
                  <td>{line.unitLabel}</td>
                  <td>{line.lineLabel}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {view.groups.map((group) => (
            <section key={group.section}>
              <h3>Section {group.section}</h3>
              <p>Waste {group.wasteLabel}</p>
              <ol>
                {group.boards.map((board, index) => (
                  <li key={index}>
                    <p>
                      {board.count} x {board.label}, {board.lengthLabel}
                    </p>
                    <ul>
                      {board.cuts.map((cut, cutIndex) => (
                        <li key={cutIndex}>
                          {cut.label}, part {cut.place}, {cut.spanLabel}
                        </li>
                      ))}
                    </ul>
                    <p>
                      Leftover {board.leftoverLabel}
                      {board.kept ? ". The leftover is kept." : null}
                    </p>
                  </li>
                ))}
              </ol>
            </section>
          ))}
        </div>
      );
    default: {
      const _exhaustive: never = view;
      return _exhaustive;
    }
  }
}
