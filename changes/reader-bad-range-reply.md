Keep reader `501 Bad range` replies terminated with CRLF when an OVER, HDR, or
LISTGROUP range is long. The diagnostic now shows a bounded prefix of the bad
range so a following pipelined reply starts on its own line.
