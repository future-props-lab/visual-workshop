import type { components } from "@generated/api";

export type ProviderInput = Omit<
  components["schemas"]["ProviderIn"],
  "expected_catalog_revision"
>;
export type ModelTestGenerationOption =
  components["schemas"]["ModelTestGenerationOptionOut"];
