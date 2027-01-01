# Original synthetic MIT F15 dynamic/unknown fall-through fixture.
class DynamicExample
  def run(value)
    value.send(:anything)
    eval("1 + 1")
    unknown_call(1, 2, 3)
    value.public_send(:other)
    @undeclared = value
  end
end
