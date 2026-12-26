package main

// peakRSS is not measured on Windows, which has no getrusage; the Windows
// test script watches the process's memory from outside instead. -1 means
// "not measured".
func peakRSS() int64 { return -1 }
