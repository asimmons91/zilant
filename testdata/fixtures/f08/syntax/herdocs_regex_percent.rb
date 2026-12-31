# Heredocs, regex/division context, percent literals, and character forms.
text = <<~TXT
  hello
  world
TXT
plain = <<-EOS
  indented terminator
  EOS
raw = <<'RAW'
no #{interp}
RAW
regex = /^[a-z]+\/[0-9]+$/i
division = 10 / 2 / 5
percents = [%q(single 'quoted'), %Q(double "quoted"), %w[one two three], %W[#{text} x], %i[a b], %I[c d], %s(sym)]
%r{foo/bar}i
%x(echo hi)
