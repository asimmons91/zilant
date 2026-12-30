// Original synthetic fixture authored for zilant F01 tests (MIT).
Texture2D scene : register(t0, space2);
SamplerState scene_sampler : register(s0, space2);

cbuffer Uniforms : register(b0, space3) {
  int tick_count;
  float mouse_x;
};

struct Input {
  float4 tex_color : COLOR0;
  float2 tex_coord : TEXCOORD0;
};

struct Output {
  float4 frag_color : SV_Target;
};

Output main(Input input) {
  Output output;
  float4 color = scene.Sample(scene_sampler, input.tex_coord) * input.tex_color;
  output.frag_color = float4(color.r, color.g, color.b, 1.0);
  return output;
}
