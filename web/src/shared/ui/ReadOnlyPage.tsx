import { createReadOnlyPages } from "@fpl/controls/read-only";
import { LoadingState } from "./LoadingState";
import { WorkshopAppChrome, WorkshopSearch } from "./WorkshopAppChrome";

export const { ReadOnlyPage, ReadOnlyCollection, ReadOnlyWorkshopLibrary } =
  createReadOnlyPages({ LoadingState, WorkshopAppChrome, WorkshopSearch });
