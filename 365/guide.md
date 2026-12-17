# Walkthrough

## 1. Design checks

This page checks a design's netlist and lists what it found.

![This page checks a design's netlist and lists what it found.](1-intro.png)

We'll load a netlist, run the checks and look at one finding.

## 2. Load the design's netlist.

![Load the design's netlist.](2-load.png)

In the app this opens the system's file dialog. The script picks the file instead.

## 3. Run the checks.

![Run the checks.](3-run.png)

The checks take a moment. The walk waits for the app's checksRun event, not a fixed delay.

## 4. Click F2 to see why it was flagged.

![Click F2 to see why it was flagged.](4-pick.png)

F2 is the one most people miss: a net with only one pin.

## 5. Its details say what to fix.

![Its details say what to fix.](5-details.png)

That's the whole loop: load, check, read.
