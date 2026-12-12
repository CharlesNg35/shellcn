import { test } from "../smoke";

test("proxmox smoke: browses the cluster inventory", () => {
  test.skip(
    true,
    "Proxmox VE needs a hypervisor host; no container image can stand in for it",
  );
});
