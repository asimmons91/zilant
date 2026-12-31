// Synthetic MIT fixture for Zilant F14 static core extraction tests.
void mrb_init_synthetic(mrb_state *mrb) {
  struct RClass *array = mrb_define_class(mrb, "Array", mrb->object_class);
  mrb_define_class(mrb, "BareError", mrb->object_class);
  mrb->kernel_module = krn = mrb_define_module(mrb, "Kernel");
  mrb_define_module(mrb, "Enumerable");
  mrb_define_method(mrb, array, "size", fn, MRB_ARGS_NONE());
  mrb_define_method(mrb, array, "length", fn, MRB_ARGS_NONE());
  mrb_define_class_method(mrb, array, "new", fn, MRB_ARGS_NONE());
  mrb_define_module_function(mrb, array, "pair", fn, MRB_ARGS_REQ(2));
  mrb_define_method(mrb, mrb->kernel_module, "puts", fn, MRB_ARGS_ANY());
  mrb_define_method(mrb, array, MRB_SYM(macro_method), fn, MRB_ARGS_NONE());
  mrb_define_const(mrb, array, "LIMIT", value);
  // mrb_define_method(mrb, array, "ghost_from_comment", fn, MRB_ARGS_NONE());
#ifdef MRB_NO_FLOAT
  mrb_define_method(mrb, array, "conditional_method", fn, MRB_ARGS_NONE());
#endif
  struct RClass *rat = mrb_define_class_id(mrb, MRB_SYM(Rat), mrb->object_class);
  mrb_define_method_id(mrb, rat, MRB_SYM(new), fn, MRB_ARGS_NONE());
  mrb_define_method_raw(mrb, rat, MRB_OPSYM(aref), m);
  mrb_define_class_method_id(mrb, rat, MRB_SYM(make), fn, MRB_ARGS_NONE());
  struct RClass *math = mrb_define_module_id(mrb, MRB_SYM(Math));
  struct RClass *domain = mrb_define_class_under_id(mrb, math, MRB_SYM(DomainError), mrb->eStandardError_class);
  mrb_define_method(mrb, domain, "msg", fn, MRB_ARGS_NONE());
  struct RClass *krn2 = mrb->kernel_module;
  mrb_define_method(mrb, krn2, "helper", fn, MRB_ARGS_NONE());
  mrb_define_const_id(mrb, array, MRB_SYM(INFINITY), mrb_float_value(mrb, INFINITY));
}

void mrb_init_synthetic_constants(mrb_state *mrb) {
  struct RClass *array = mrb_class_get(mrb, "Array");
  struct RClass *constants = mrb_define_module_under(mrb, array, "Constants");
#define define_const(SYM) do { mrb_define_const(mrb, constants, #SYM, mrb_int_value(mrb, SYM)); } while (0)
#include "const.cstub"
}
