import { createContext } from "react";

/** Only identity belongs to the host. Each drawer owns its own submission and recovery. */
export type GenerationIdentity = Readonly<{ owner: string; service: string }>;
export const GenerationIdentityContext = createContext<GenerationIdentity | null>(null);
