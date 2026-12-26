/* tslint:disable */
/* eslint-disable */

export function findStars(gameDesc: any, rule: any, seeds: any): void;

export function generate(seed: any, gameDesc: any): any;

export function scanStarIndexes(seed: number, game_desc: any, rule: any): void;

export function searchStar(seed: any, gameDesc: any, rule: any): any;

export type InitInput = RequestInfo | URL | Response | BufferSource | WebAssembly.Module;

export interface InitOutput {
    readonly memory: WebAssembly.Memory;
    readonly findStars: (a: any, b: any, c: any) => void;
    readonly generate: (a: any, b: any) => [number, number, number];
    readonly scanStarIndexes: (a: number, b: any, c: any) => [number, number];
    readonly searchStar: (a: any, b: any, c: any) => [number, number, number];
    readonly wasm_bindgen_a3267985f7f9e131___convert__closures_____invoke___wasm_bindgen_a3267985f7f9e131___JsValue__core_37adf5fa73ae8b92___result__Result_____wasm_bindgen_a3267985f7f9e131___JsError___true_: (a: number, b: number, c: any) => [number, number];
    readonly __wbindgen_malloc: (a: number, b: number) => number;
    readonly __wbindgen_realloc: (a: number, b: number, c: number, d: number) => number;
    readonly __wbindgen_exn_store: (a: number) => void;
    readonly __externref_table_alloc: () => number;
    readonly __wbindgen_externrefs: WebAssembly.Table;
    readonly __wbindgen_destroy_closure: (a: number, b: number) => void;
    readonly __externref_table_dealloc: (a: number) => void;
    readonly __wbindgen_start: () => void;
}

export type SyncInitInput = BufferSource | WebAssembly.Module;

/**
 * Instantiates the given `module`, which can either be bytes or
 * a precompiled `WebAssembly.Module`.
 *
 * @param {{ module: SyncInitInput }} module - Passing `SyncInitInput` directly is deprecated.
 *
 * @returns {InitOutput}
 */
export function initSync(module: { module: SyncInitInput } | SyncInitInput): InitOutput;

/**
 * If `module_or_path` is {RequestInfo} or {URL}, makes a request and
 * for everything else, calls `WebAssembly.instantiate` directly.
 *
 * @param {{ module_or_path: InitInput | Promise<InitInput> }} module_or_path - Passing `InitInput` directly is deprecated.
 *
 * @returns {Promise<InitOutput>}
 */
export default function __wbg_init (module_or_path?: { module_or_path: InitInput | Promise<InitInput> } | InitInput | Promise<InitInput>): Promise<InitOutput>;
