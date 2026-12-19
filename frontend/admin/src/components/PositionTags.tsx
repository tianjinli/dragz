import type { PositionRef } from "@/types";

import { EntityTags } from "./EntityTags";

/**
 * Position tags for member and invite rows.
 *
 * A disabled position (`enabled === false`) stays on the member — disabling only
 * stops new assignments, and hiding the tag would misreport the roster and
 * contradict the delete guard that still counts it. Rendering is the shared
 * `EntityTags` one, so a position looks the same here, in the invite list and in
 * the profile.
 */
export function PositionTags({ items }: { items?: PositionRef[] }) {
  return <EntityTags items={items} />;
}
