import { useRef } from "react";
import { Canvas } from "@react-three/fiber";
import { Grid, Html, OrbitControls, TransformControls } from "@react-three/drei";
import { BoxGeometry, DoubleSide, EdgesGeometry, MOUSE, type Mesh } from "three";
import type { PositionIn } from "./document";
import { rotationDegFromQuaternion, type PieceBox, type ScenePiece } from "./scene";

// The 12 edges of a 1 in cube. Each nominal overlay scales this one geometry.
const unitBoxEdges = createUnitBoxEdges();

function createUnitBoxEdges(): EdgesGeometry {
  const unitBox = new BoxGeometry(1, 1, 1);
  const edges = new EdgesGeometry(unitBox);
  unitBox.dispose();
  return edges;
}

// A placeholder has a different color, so the user does not read its size as the physical size.
const solidColors = {
  sized: { idle: "#d8b07a", selected: "#f0d4a8" },
  "missing-material": { idle: "#b5565f", selected: "#e58f97" },
} as const satisfies Record<PieceBox["kind"], { readonly idle: string; readonly selected: string }>;

export type EditorTool = "move" | "rotate";

export function EditorCanvas(props: {
  readonly pieces: readonly ScenePiece[];
  readonly selectedId: string | null;
  readonly snapStepIn: number;
  readonly showNominal: boolean;
  readonly tool: EditorTool;
  readonly lengthDraft: string;
  readonly onLengthDraft: (value: string) => void;
  readonly onLengthCommit: (raw: string) => void;
  readonly onSelect: (id: string | null) => void;
  readonly onMove: (id: string, positionIn: PositionIn) => void;
  readonly onRotate: (id: string, rotationDeg: PositionIn) => void;
  readonly onPieceMenu: (id: string, x: number, y: number) => void;
}) {
  const { selectedId } = props;
  const selectedRef = useRef<Mesh>(null!);
  // R3F drops a hit that has no pointer handler, then treats a short click as empty space.
  // The gizmo handles have no handler. mouseDown means the control raycast hit a handle.
  // The click event runs after pointerup, so the flag stays set until the next frame.
  const gizmoHeld = useRef(false);
  const dragStart = useRef<PositionIn | null>(null);
  const dragStartRotation = useRef<PositionIn | null>(null);
  return (
    <div
      className="editor-canvas"
      onContextMenu={(event) => {
        event.preventDefault();
      }}
    >
      <Canvas
        camera={{ position: [48, 36, 48], fov: 50 }}
        onPointerMissed={() => {
          if (gizmoHeld.current) {
            return;
          }
          props.onSelect(null);
        }}
      >
        <color attach="background" args={["#1e1e1e"]} />
        <ambientLight intensity={0.5} />
        <directionalLight position={[50, 100, 50]} intensity={1} />
        <Grid
          infiniteGrid
          cellSize={1}
          sectionSize={12}
          cellColor="#3a3a3a"
          sectionColor="#6e6e6e"
          fadeDistance={200}
          side={DoubleSide}
        />
        <GridLengthNotes />
        {props.pieces.map((piece) => (
          <mesh
            key={piece.id}
            ref={piece.id === selectedId ? selectedRef : undefined}
            position={piece.positionIn}
            quaternion={piece.quaternion}
            onClick={(event) => {
              event.stopPropagation();
              props.onSelect(piece.id);
            }}
            onContextMenu={(event) => {
              event.stopPropagation();
              event.nativeEvent.preventDefault();
              props.onSelect(piece.id);
              props.onPieceMenu(piece.id, event.nativeEvent.clientX, event.nativeEvent.clientY);
            }}
          >
            <boxGeometry args={piece.box.solid} />
            <meshStandardMaterial
              color={solidColors[piece.box.kind][piece.id === selectedId ? "selected" : "idle"]}
              polygonOffset={props.showNominal}
              polygonOffsetFactor={1}
              polygonOffsetUnits={1}
            />
            {props.showNominal && piece.box.kind === "sized" && (
              // A child follows the solid during a gizmo drag. The overlay takes no pointer hit.
              <lineSegments geometry={unitBoxEdges} scale={piece.box.nominal} raycast={ignorePointer}>
                <lineBasicMaterial color="#8ab4f8" />
              </lineSegments>
            )}
            {piece.id === selectedId && (
              <Html position={[0, piece.box.solid[1] / 2 + 1, 0]} center>
                <form
                  className="editor-length"
                  onSubmit={(event) => {
                    event.preventDefault();
                    const field = event.currentTarget.elements.namedItem("length");
                    props.onLengthCommit(field instanceof HTMLInputElement ? field.value : "");
                  }}
                  onPointerDown={(event) => event.stopPropagation()}
                >
                  <label>
                    Length (in)
                    <input
                      name="length"
                      inputMode="decimal"
                      aria-label="Length (in)"
                      value={props.lengthDraft}
                      onChange={(event) => props.onLengthDraft(event.target.value)}
                      onBlur={(event) => props.onLengthCommit(event.currentTarget.value)}
                    />
                  </label>
                </form>
              </Html>
            )}
          </mesh>
        ))}
        {selectedId !== null && (
          // The key makes the control attach again when the selection moves to another mesh.
          <TransformControls
            key={selectedId}
            object={selectedRef}
            mode={props.tool === "rotate" ? "rotate" : "translate"}
            space={props.tool === "rotate" ? "local" : "world"}
            translationSnap={props.tool === "move" ? props.snapStepIn : null}
            onMouseDown={() => {
              gizmoHeld.current = true;
              const mesh = selectedRef.current;
              dragStart.current =
                mesh === null || mesh === undefined ? null : [mesh.position.x, mesh.position.y, mesh.position.z];
              dragStartRotation.current =
                mesh === null || mesh === undefined ? null : rotationDegFromQuaternion(quaternionOf(mesh));
            }}
            onMouseUp={() => {
              const mesh = selectedRef.current;
              if (mesh !== null && mesh !== undefined) {
                if (props.tool === "rotate") {
                  const start = dragStartRotation.current;
                  const rotationDeg = rotationDegFromQuaternion(quaternionOf(mesh));
                  if (start !== null && !sameTriple(rotationDeg, start)) {
                    props.onRotate(selectedId, rotationDeg);
                  }
                } else {
                  const start = dragStart.current;
                  if (start !== null && positionMoved(mesh.position, start)) {
                    props.onMove(selectedId, [mesh.position.x, mesh.position.y, mesh.position.z]);
                  }
                }
              }
              requestAnimationFrame(() => {
                gizmoHeld.current = false;
              });
            }}
          />
        )}
        {/* Right button opens the piece menu, so pan is the middle button. */}
        <OrbitControls
          makeDefault
          enableRotate
          enablePan
          enableZoom
          mouseButtons={{ LEFT: MOUSE.ROTATE, MIDDLE: MOUSE.PAN, RIGHT: undefined }}
        />
      </Canvas>
    </div>
  );
}

const gridMarkIn = 12;
const gridMarkReachIn = 120;

function GridLengthNotes() {
  const marks: number[] = [];
  for (let inch = -gridMarkReachIn; inch <= gridMarkReachIn; inch += gridMarkIn) {
    marks.push(inch);
  }
  return (
    <group>
      {marks.map((inch) => (
        <group key={inch}>
          {/* Marks sit on the far edges, on the grid line they name, so they stay off the pieces. */}
          <Html position={[inch, 0.05, -gridMarkReachIn]} center zIndexRange={[1, 0]} style={{ pointerEvents: "none" }}>
            <span className="editor-grid-note">{inch === 0 ? "0 in" : inch}</span>
          </Html>
          {inch !== -gridMarkReachIn && (
            <Html position={[-gridMarkReachIn, 0.05, inch]} center zIndexRange={[1, 0]} style={{ pointerEvents: "none" }}>
              <span className="editor-grid-note">{inch}</span>
            </Html>
          )}
        </group>
      ))}
    </group>
  );
}

function quaternionOf(mesh: Mesh): readonly [number, number, number, number] {
  return [mesh.quaternion.x, mesh.quaternion.y, mesh.quaternion.z, mesh.quaternion.w];
}

function sameTriple(value: PositionIn, start: PositionIn): boolean {
  return value[0] === start[0] && value[1] === start[1] && value[2] === start[2];
}

function ignorePointer() {}

function positionMoved(position: { readonly x: number; readonly y: number; readonly z: number }, start: PositionIn): boolean {
  return position.x !== start[0] || position.y !== start[1] || position.z !== start[2];
}
