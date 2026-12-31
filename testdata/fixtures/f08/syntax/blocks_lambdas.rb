# Blocks, lambdas, block params, and chaining.
items = [1, 2, 3, 4]
evens = items.select { |x| x.even? }
mapped = items.map do |x|
  x * 2
end
chained = items
  .select { |x| x > 1 }
  .map { |x| x + 1 }
with_index = items.each_with_index { |(item, index)| puts item if index > 0 }
locals = items.each { |x; acc| acc = x }
fn = ->(x, y = 1) { x + y }
fn2 = -> x { x * 2 }
fn3 = -> { :ok }
fn.call(1)
items.each(&:to_s)
items.each(&method(:puts))
