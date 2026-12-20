import {useSyncExternalStore} from "react";
import {getLocationSnapshot, subscribeLocation} from "./navigation";

export function useLocation(): string {
  return useSyncExternalStore(subscribeLocation, getLocationSnapshot, () => "/");
}
