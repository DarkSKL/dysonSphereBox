import * as THREE from 'three';
import type { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';
import { KTX2Loader } from 'three/examples/jsm/loaders/KTX2Loader.js';
import type { TranscoderUrls } from './models';

// =============== 盒子模型解码 ===============
// 盒子沿用 KTX2。独立建造页产物只含 WebP 与 Meshopt，在构建阶段换用对应的解码器。
export function connectModelDecoder(loader: GLTFLoader, renderer: THREE.WebGLRenderer, transcoder?: TranscoderUrls): () => void {
  const manager = new THREE.LoadingManager();
  if (transcoder) {
    manager.setURLModifier((url) => (url.endsWith('basis_transcoder.js') ? transcoder.js : url.endsWith('basis_transcoder.wasm') ? transcoder.wasm : url));
  }
  const ktx2 = new KTX2Loader(manager).detectSupport(renderer);
  loader.setKTX2Loader(ktx2);
  return () => ktx2.dispose();
}
