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
}
