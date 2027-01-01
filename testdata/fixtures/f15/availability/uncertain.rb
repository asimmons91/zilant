# Original synthetic MIT F15 uncertain/absent-profile fixture.
class Uncertain
  def run(value)
    value.send(:anything)
    Time.now
    Complex(1, 2) if defined?(Complex)
    Data.define(:x) if defined?(Data)
  end
end
