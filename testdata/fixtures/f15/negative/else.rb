# Original synthetic MIT F15 else-branch control-flow fixture.
class ElseCalc
  def run
    if true
      1
    else
      takes_integer("bad")
    end
  end
end
