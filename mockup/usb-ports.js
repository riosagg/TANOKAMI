// Keep IDs aligned with Get-Boards in usb_dashboard.ps1. VID/PID identify
// the transport only. The ROM check determines which firmware can be used.
window.TanokamiPorts = (() => {
  const ports = [[0x303a,0x1001,'usb'],[0x10c4,0xea60,'uart'],[0x1a86,0x7523,'uart'],
    [0x1a86,0x55d4,'uart'],[0x1a86,0x55d3,'uart']];
  return {
    select: () => navigator.serial.requestPort({filters:ports.map(([usbVendorId,usbProductId])=>({usbVendorId,usbProductId}))}),
    link: info => ports.find(([v,p]) => v===info.usbVendorId && p===info.usbProductId)?.[2]
  };
})();
