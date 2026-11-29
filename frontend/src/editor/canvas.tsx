import { Canvas } from "@react-three/fiber";
import { Grid, OrbitControls } from "@react-three/drei";
import { DoubleSide } from "three";

export function EditorCanvas() {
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
        <OrbitControls makeDefault />
      </Canvas>
    </div>
  );
}
