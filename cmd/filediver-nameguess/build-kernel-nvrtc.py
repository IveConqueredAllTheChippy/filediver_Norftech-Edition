import ctypes, sys
lib = ctypes.CDLL(sys.argv[1])
src = open(sys.argv[2],'rb').read()
prog = ctypes.c_void_p()
assert lib.nvrtcCreateProgram(ctypes.byref(prog), src, b"kernel.cu", 0, None, None) == 0
opts = [o.encode() for o in sys.argv[4:]]
arr = (ctypes.c_char_p*len(opts))(*opts)
r = lib.nvrtcCompileProgram(prog, len(opts), arr)
n = ctypes.c_size_t(); lib.nvrtcGetProgramLogSize(prog, ctypes.byref(n))
log = ctypes.create_string_buffer(n.value); lib.nvrtcGetProgramLog(prog, log)
print(log.value.decode())
if r: sys.exit("compile failed %d" % r)
lib.nvrtcGetPTXSize(prog, ctypes.byref(n)); ptx = ctypes.create_string_buffer(n.value); lib.nvrtcGetPTX(prog, ptx)
open(sys.argv[3],'wb').write(ptx.value)
if any(o.startswith(b"--gpu-architecture=sm_") for o in opts):
    lib.nvrtcGetCUBINSize(prog, ctypes.byref(n)); cb = ctypes.create_string_buffer(n.value); lib.nvrtcGetCUBIN(prog, cb)
    open(sys.argv[3]+".cubin",'wb').write(cb.raw)
