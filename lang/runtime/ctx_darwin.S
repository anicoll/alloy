// The context switch for macOS: sched.c has the same for ELF, and says what is
// on the stack.
#if defined(__APPLE__)
.section __TEXT,__text,regular,pure_instructions
.p2align 4
.globl _rt_ctx_switch
.private_extern _rt_ctx_switch
_rt_ctx_switch:
#if defined(__x86_64__)
  pushq %rbp
  pushq %rbx
  pushq %r12
  pushq %r13
  pushq %r14
  pushq %r15
  movq %rsp, (%rdi)
  movq %rsi, %rsp
  popq %r15
  popq %r14
  popq %r13
  popq %r12
  popq %rbx
  popq %rbp
  popq %rcx
  jmpq *%rcx
#else
  sub sp, sp, #160
  stp x19, x20, [sp, #0]
  stp x21, x22, [sp, #16]
  stp x23, x24, [sp, #32]
  stp x25, x26, [sp, #48]
  stp x27, x28, [sp, #64]
  stp x29, x30, [sp, #80]
  stp d8, d9, [sp, #96]
  stp d10, d11, [sp, #112]
  stp d12, d13, [sp, #128]
  stp d14, d15, [sp, #144]
  mov x9, sp
  str x9, [x0]
  mov sp, x1
  ldp x19, x20, [sp, #0]
  ldp x21, x22, [sp, #16]
  ldp x23, x24, [sp, #32]
  ldp x25, x26, [sp, #48]
  ldp x27, x28, [sp, #64]
  ldp x29, x30, [sp, #80]
  ldp d8, d9, [sp, #96]
  ldp d10, d11, [sp, #112]
  ldp d12, d13, [sp, #128]
  ldp d14, d15, [sp, #144]
  add sp, sp, #160
  ret
#endif

.p2align 4
.globl _rt_task_trampoline
.private_extern _rt_task_trampoline
_rt_task_trampoline:
#if defined(__x86_64__)
  movq %r12, %rdi
  andq $-16, %rsp
  callq *%r13
  ud2
#else
  mov x0, x19
  blr x20
  brk #1
#endif
.subsections_via_symbols
#elif defined(__ELF__)
.section .note.GNU-stack,"",%progbits
#endif
