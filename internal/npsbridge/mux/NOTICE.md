# NPS multiplexer

The frame codec and stream flow control in this directory come from `lib/nps_mux` in the local NPS repository, commit `3b6e1ae6a21c398d3776ac186cae84cdaedb5162` (client 0.26.38). The original [GPL-3.0 license](LICENSE) is included.

AI-NPC adapted the queues, connection shutdown, and ping handling for use in a long-lived process. The frame layout and flow-control fields retain the NPS 0.26 format.
