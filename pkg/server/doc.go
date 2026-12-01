// Package server exposes ordinary Ferret modules through the Ferret plugin
// gRPC protocol.
//
// Implementation notes:
//   - Module exports are discovered by letting each module register into a
//     local runtime.Library and then building runtime.Functions from that
//     library. Function names and arity are available from that contract;
//     parameter names, summaries, and return types are reported generically
//     because Ferret does not currently expose richer function metadata.
//   - NONE, booleans, integers, floats, strings, binary values, concrete
//     *runtime.Array values, and concrete *runtime.Object values are transported
//     by value. Other runtime values are retained by the plugin process and
//     represented as remote handles.
//   - Handles advertise capabilities from runtime interfaces: KeyReadable for
//     member access, MethodCaller for method calls, Iterable/Iterator for
//     iteration, and io.Closer for close/release cleanup.
package server
