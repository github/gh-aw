# Visualization fixture slides

Synthetic slides for build/visualization.test.mjs and story/check.test.mjs: classified, partial and unclassified slides, a header, a `continuity` repeat and custom techniques.

### Sorting the mail room {#title-card}

#### Summary

The fictional mail room sorts every parcel before lunch.

#### Keywords

mail room, sorting

#### Captions

- The fictional mail room sorts every parcel before lunch.
- That is the whole point of this slide.

#### Visualization

slide-type: title

### Intake {#band-intake}

#### Summary

Band header (intake): how parcels arrive and queue.

#### Keywords

intake, arrivals

#### Captions

- Band header (intake): how parcels arrive and queue.
- That is the whole point of this slide.

#### Visualization

slide-type: header

### The queue keeps growing {#queue-growth}

#### Summary

Parcels pile up faster than the morning shift clears them.

#### Keywords

backlog, queue length

#### Captions

- Parcels pile up faster than the morning shift clears them.
- That is the whole point of this slide.

#### Visualization

slide-type: data
analytical-intent: temporal
narrative-pattern: accumulation
techniques: line-chart, sparkline
composition: single
animation: progressive-reveal
devices: annotation, reference-line

### Weekdays split the queue {#queue-weekly}

#### Summary

Mondays carry twice the parcels of any other weekday.

#### Keywords

weekday, seasonality

#### Captions

- Mondays carry twice the parcels of any other weekday.
- That is the whole point of this slide.

#### Visualization

slide-type: data
analytical-intent: temporal, comparison
narrative-pattern: contrast
techniques: line-chart, small-multiples
composition: juxtaposed
animation: staged-transition
devices: direct-labels
continuity: same axis as the previous slide so the weekday split reads as a zoom

### Where parcels come from {#queue-sources}

#### Summary

Most parcels come from three senders.

#### Keywords

senders, sources

#### Captions

- Most parcels come from three senders.
- That is the whole point of this slide.

### Triage routes {#triage-flow}

#### Summary

Every parcel takes one of four routes after triage.

#### Keywords

routing, triage

#### Captions

- Every parcel takes one of four routes after triage.
- That is the whole point of this slide.

#### Visualization

slide-type: diagram
techniques: sankey
composition: single
animation: playhead
devices: annotation

### Triage lanes {#triage-lanes}

#### Summary

Each route has its own lane and owner.

#### Keywords

lanes, owners

#### Captions

- Each route has its own lane and owner.
- That is the whole point of this slide.

#### Visualization

slide-type: diagram
techniques: sankey, swimlane

### Layers of review {#review-strata}

#### Summary

Reviews settle in layers, oldest at the bottom.

#### Keywords

review layers, history

#### Captions

- Reviews settle in layers, oldest at the bottom.
- That is the whole point of this slide.

#### Visualization

slide-type: concept
techniques: custom:sediment-strata, illustration
composition: nested
animation: custom:slow-settle

### Open questions {#open-questions}

#### Summary

Some parcels still have no clear owner.

#### Keywords

owners, unknowns

#### Captions

- Some parcels still have no clear owner.
- That is the whole point of this slide.

#### Visualization

techniques: table

### Closing the room {#closing-notes}

#### Summary

The room closes once the last parcel is routed.

#### Keywords

closing, wrap-up

#### Captions

- The room closes once the last parcel is routed.
- That is the whole point of this slide.
