// Package dockerutils makes a program usable as process 1 of a container.
//
// Importing it is enough: on Linux it starts a process reaper, which removes
// child processes that nobody waits for. The reaper only works in process 1.
// There it also collects the exit status of the processes that the program
// starts itself, so Wait and Run of os/exec can fail with "no child processes".
package dockerutils
