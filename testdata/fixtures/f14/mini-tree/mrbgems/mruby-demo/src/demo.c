// Synthetic MIT fixture for Zilant F14 gem uncertainty extraction tests.
void mrb_init_demo(mrb_state *mrb) {
  struct RClass *demo = mrb_define_class(mrb, "Demo", mrb->object_class);
  mrb_define_method(mrb, demo, "run", fn, MRB_ARGS_NONE());
}
