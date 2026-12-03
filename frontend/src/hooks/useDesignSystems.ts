import { useCallback, useEffect, useRef, useState } from "react";
import toast from "react-hot-toast";
import {
  defaultDesignSystemsClient,
  DesignSystemsClient,
  DesignSystemPayload,
} from "../lib/design-systems";
import { DesignSystem } from "../types";

export function useDesignSystems(
  client: DesignSystemsClient = defaultDesignSystemsClient
) {
  const [designSystems, setDesignSystems] = useState<DesignSystem[]>([]);
  const [loadStatus, setLoadStatus] = useState<"loading" | "ready" | "error">("loading");
  const latestRequest = useRef(0);

  const refreshDesignSystems = useCallback(async () => {
    const request = ++latestRequest.current;
    setLoadStatus("loading");
    try {
      const systems = await client.fetchDesignSystems();
      if (request !== latestRequest.current) return;
      setDesignSystems(systems);
      setLoadStatus("ready");
    } catch (error) {
      if (request !== latestRequest.current) return;
      setLoadStatus("error");
      console.error("Failed to load design systems", error);
      toast.error("无法从后端加载设计系统。", {
        position: "bottom-center",
        style: { pointerEvents: "none" },
      });
    }
  }, [client]);

  useEffect(() => {
    void refreshDesignSystems();
    return () => {
      latestRequest.current += 1;
    };
  }, [refreshDesignSystems]);

  const create = useCallback(
    async (payload: DesignSystemPayload) => {
      const created = await client.createDesignSystem(payload);
      setDesignSystems((current) => [...current, created]);
      return created;
    },
    [client]
  );

  const update = useCallback(
    async (id: string, payload: Partial<DesignSystemPayload>) => {
      const updated = await client.updateDesignSystem(id, payload);
      setDesignSystems((current) =>
        current.map((designSystem) =>
          designSystem.id === updated.id ? updated : designSystem
        )
      );
      return updated;
    },
    [client]
  );

  const remove = useCallback(
    async (id: string) => {
      await client.deleteDesignSystem(id);
      setDesignSystems((current) =>
        current.filter((designSystem) => designSystem.id !== id)
      );
    },
    [client]
  );

  return {
    designSystems,
    loadStatus,
    createDesignSystem: create,
    updateDesignSystem: update,
    deleteDesignSystem: remove,
    refreshDesignSystems,
  };
}
