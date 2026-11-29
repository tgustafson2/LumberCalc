import { Canvas } from "@react-three/fiber";
import { Grid, OrbitControls } from "@react-three/drei";
import { DoubleSide } from "three";
import type { DesignDocument } from "../api";
import { scenePieces } from "./scene";

export function EditorCanvas(props: { readonly document: DesignDocument }) {
  return (
    <div className="editor-canvas">
      <Canvas camera={{ position: [48, 36, 48], fov: 50 }}>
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
        {scenePieces(props.document).map((piece) => (
          <mesh key={piece.id} position={piece.positionIn} quaternion={piece.quaternion}>
            {/* The 1 in by 1 in cross-section is a placeholder until the material size is read. */}
            <boxGeometry args={[piece.lengthIn, 1, 1]} />
            <meshStandardMaterial color="#d8b07a" />
          </mesh>
        ))}
        <OrbitControls makeDefault />
      </Canvas>
    </div>
  );
}
