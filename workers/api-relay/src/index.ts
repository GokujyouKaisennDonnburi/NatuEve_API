/**
 * NatuEve API の中継用 Worker のエントリ（ADR-0034）。転送の処理は ./relay.ts にある。
 *
 * workerd はこのファイルの名前付き export をすべて Worker の入口として扱い、関数か ExportedHandler でない値があると起動しない。
 * そのため default 以外を export しない。
 */
import { relay } from "./relay";

export default {
  fetch(request, env) {
    return relay(request, env);
  },
} satisfies ExportedHandler<Env>;
