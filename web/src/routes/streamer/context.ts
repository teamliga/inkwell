import { useOutletContext } from "react-router";

// sel is the profile an admin picked ("" for the account's own); search keeps it on links.
export type StreamerContext = { sel: string; search: string; isAdmin: boolean };

export const useStreamerContext = () => useOutletContext<StreamerContext>();
