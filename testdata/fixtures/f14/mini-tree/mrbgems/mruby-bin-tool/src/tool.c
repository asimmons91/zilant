// Synthetic MIT fixture for Zilant F14 bin-gem exclusion tests.
void mrb_init_tool(mrb_state *mrb) {
  mrb_define_class(mrb, "ToolOnly", mrb->object_class);
}
