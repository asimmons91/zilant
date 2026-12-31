# Literals, operators, calls, splats, and method-name forms.
dec = 1_000
hex = 0xFF
bin = 0b1010
oct = 0o755
old_oct = 0755
flt = 1.25
exp = 1e3
exp2 = 2.5E-2
char = ?a
sym = :symbol
quoted_sym = :"quoted symbol"
single = 'single \' quote'
double = "double #{dec} line\n"
backtick = `echo hi`
arr = [1, 2, *[3, 4]]
hash = { a: 1, "b" => 2, **{ c: 3 } }
empty = {}
empty_arr = []
puts dec, hex, bin, oct, old_oct, flt, exp, exp2, char, sym, quoted_sym
puts single, double, backtick, arr, hash, empty, empty_arr
value = (arr[0] + 2) * 3 - 4 / 2 % 2 ** 2
bool = true && false || !nil
cmp = 1 <=> 2
eq = 1 == 1 && 1 != 2
rng = 1..3
rng2 = 1...3
obj = nil
safe = obj&.to_s
defined = defined?(value)
constant_path = Game::Constants::LIMIT
global = $stdout
inst = @x
classvar = @@x
