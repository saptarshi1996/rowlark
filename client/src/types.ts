// The shapes shared with Go, taken from the generated bindings so that they
// cannot drift from it.
import type * as Go from "../bindings/rowlark/app/models";
import type { Service } from "../bindings/rowlark/app";

// The bindings allow null for every Go slice. Ours are never nil (a Go test
// checks that), so drop the null.
type Strict<T> = T extends null ? never : T extends (infer U)[] ? Strict<U>[] : T extends object ? { [K in keyof T]: Strict<T[K]> } : T;

export type Api = {
  [K in keyof typeof Service]: (...args: Parameters<(typeof Service)[K]>) => Promise<Strict<Awaited<ReturnType<(typeof Service)[K]>>>>;
};

export type CommitResult = Strict<Go.CommitResult>;
export type Review = Strict<Go.Review>;
export type Column = Strict<Go.Column>;
export type Connection = Strict<Go.Connection>;
export type Database = Strict<Go.Database>;
export type Form = Go.Form;
export type Home = Strict<Go.Home>;
export type Page = Strict<Go.Page>;
export type Query = Go.Query;
export type Ref = Go.Ref;
export type Result = Strict<Go.Result>;
export type Row = Strict<Go.Row>;
export type Source = Strict<Go.Source>;
export type Workspace = Strict<Go.Workspace>;

/** What only the desktop can do. */
export interface System {
  copy(text: string): Promise<void>;
  open(url: string): Promise<void>;
}
