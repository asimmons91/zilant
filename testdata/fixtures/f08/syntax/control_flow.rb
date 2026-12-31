# Control flow, definitions, modifiers, and statement forms.
sum = 0
for i in 1..10
  sum += i
end
while sum > 0
  sum -= 1
end
until sum >= 3
  sum += 1
end
if sum == 3 then
  :three
elsif sum == 2
  :two
else
  :other
end
unless sum < 0
  sum
end
sum += 1 while sum < 5
sum -= 1 until sum <= 2
result = case sum
when 1, 2
  :low
when 3..5
  :mid
else
  :high
end
begin
  risky
rescue StandardError => error
  handle(error)
  retry if error
rescue
  fallback
else
  ok
ensure
  cleanup
end
begin
  x = 1
end while x < 2
class << self
  def singleton
    :ok
  end
end
module Outer
  class Inner
    def value
      super
    end
  end
end
alias new_name old_name
undef old_name
BEGIN { setup }
END { teardown }
def wrapper
  yield 1, 2
end
