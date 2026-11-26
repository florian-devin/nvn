/**
 * Every text shown by the UI (REQ-UI-001). Keep wording here so that it stays
 * consistent and can be translated later.
 */
export const strings = {
  product: "nvn",
  productPill: "Netlist compare",
  steps: {
    load: "Load & configure",
    results: "Results",
    resultsDisabled: "Run a comparison to see results",
  },
  header: {
    settings: "Settings",
  },
  load: {
    title: "Compare two SPICE netlists",
    lead:
      "Devices are matched by connectivity and parameters, not by instance name. " +
      "Load two files or folders in any supported dialect — the format is detected automatically.",
    dialectsLabel: "Supported dialects",
    dialects: [
      { label: "HSPICE", hint: "Synopsys HSPICE" },
      { label: "Eldo", hint: "Siemens Eldo" },
      { label: "Spectre", hint: "Cadence Spectre native syntax" },
      { label: "CDL / SPI", hint: "Circuit Description Language, .spi and .cdl files" },
      { label: "DSPF", hint: "Detailed standard parasitic format, e.g. Calibre PEX output" },
      { label: "SPICE", hint: "Generic SPICE, e.g. ngspice" },
    ],
    sideA: "Reference",
    sideB: "Candidate",
    sideEmpty: "No netlist given.",
    sidePending: "Netlist loading is not available in this version yet.",
    startHint: "Start nvn with the two netlists to compare:",
    startCommand: "nvn schematic.cir layout_pex.scs",
  },
  settings: {
    title: "Settings",
    close: "Close settings",
    sections: { about: "About" },
    version: "Version",
    cpu: "CPU",
    memory: "Memory",
    configDir: "Configuration directory",
    notices: "Third-party notices",
    quit: "Quit nvn",
    quitConfirm: "Stop nvn? Every nvn tab stops working until you start it again.",
    quitCancel: "Cancel",
    quitError: "nvn could not be stopped",
  },
  connection: {
    lost: "nvn is not running anymore.",
    lostHint: "Start it again with the nvn command in a terminal, then open the new link it prints.",
    stopped: "nvn has stopped.",
    stoppedHint: "You can close this tab.",
    loadError: "Could not reach nvn",
  },
  loading: "Loading…",
} as const;
