// @panyam/tsappkit-solid — Solid adapter for @panyam/tsappkit.
//
// Framework reactivity lives here so tsappkit core stays framework-neutral.
// SolidIsland bridges a Solid root into the tsappkit component lifecycle.
// signalView backs a typed view-interface method with a Solid signal.
// useView attaches a view to a presenter's Port while the island is active.
// solidPopoutEvents keeps Solid's handlers working in tsappkit-dock popout windows.
export { SolidIsland } from './SolidIsland';
export { signalView } from './signalView';
export { useView } from './useView';
export { solidPopoutEvents } from './popoutEvents';
